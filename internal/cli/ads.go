package cli

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/revenuecat/cli/internal/api"
	"github.com/revenuecat/cli/internal/output"
)

const adsSandboxEventsShown = 10

func newAdsCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "ads",
		Short: "Check your ads setup and manage ad units and rewards",
		Long: `RevenueCat Ads tracks the ads your app shows (impressions, clicks and ad
revenue) and can grant rewards for rewarded ads.`,
		Example: `  rc ads status
  rc ads units list --ad-format rewarded
  rc ads rewards list`,
	}
	cmd.AddCommand(newAdsStatusCmd(), newAdsUnitsCmd(), newAdsRewardsCmd())
	return cmd
}

func newAdsUnitsCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "units",
		Short: "List and refresh ad units",
		Long:  `Ad units come from the ad mediation platform connected to the project (AdMob).`,
	}
	cmd.AddCommand(newAdsUnitsListCmd(), newAdsUnitsRefreshCmd())
	return cmd
}

func newAdsUnitsListCmd() *cobra.Command {
	var opts api.AdUnitListOptions
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List ad units",
		Long:  `Lists the project's ad units with their format and mediation platform.`,
		Example: `  rc ads units list
  rc ads units list --name level --ad-format rewarded --ad-format rewarded_interstitial
  rc ads units list --json | jq -r '.data.items[].id'`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			rt := RuntimeFrom(cmd.Context())
			projectID, err := requireProject(rt)
			if err != nil {
				return err
			}
			client, err := rt.API()
			if err != nil {
				return err
			}
			page, err := client.Ads.Units(cmd.Context(), projectID, opts)
			if err != nil {
				return err
			}
			rows := make([][]string, 0, len(page.Items))
			for _, u := range page.Items {
				rows = append(rows, []string{u.ID, u.DisplayName, string(u.AdFormat), string(u.Mediator)})
			}
			return renderList(rt, page, output.Table{
				Columns: []string{"ID", "NAME", "FORMAT", "MEDIATOR"},
				Rows:    rows,
				Empty:   "no ad units",
			})
		},
	}
	addListFlags(cmd, &opts.ListOptions)
	cmd.Flags().StringVar(&opts.Name, "name", "", "only ad units whose name contains this text, ignoring case")
	cmd.Flags().StringSliceVar(&opts.Format, "ad-format", nil, "only these formats: app_open, banner, interstitial, native, rewarded, rewarded_interstitial, other (repeatable)")
	cmd.Flags().StringSliceVar(&opts.Mediator, "mediator", nil, "only these mediation platforms: admob (repeatable)")
	return cmd
}

func newAdsUnitsRefreshCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "refresh",
		Short: "Sync ad units from AdMob now",
		Long: `Syncs the project's ad units from AdMob. Use it when an ad unit you just
created in AdMob is missing from rc ads units list.`,
		Example: `  rc ads units refresh`,
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			rt := RuntimeFrom(cmd.Context())
			projectID, err := requireProject(rt)
			if err != nil {
				return err
			}
			client, err := rt.API()
			if err != nil {
				return err
			}
			err = client.Ads.RefreshUnits(cmd.Context(), projectID)
			var apiErr *api.APIError
			if errors.As(err, &apiErr) && apiErr.Status == http.StatusUnprocessableEntity {
				return WithHint(err, "Check the AdMob connection: "+dashboardURL(projectID, "integrations"))
			}
			if err != nil {
				return err
			}
			rt.Out.Success("Refreshed ad units from AdMob")
			return rt.Out.Render(map[string]any{"ok": true})
		},
	}
}

func newAdsRewardsCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "rewards",
		Short: "List and show ad rewards",
		Long: `An ad reward gives a customer an entitlement for a while, or an amount of
in-app currency, after they watch a rewarded ad.`,
	}
	cmd.AddCommand(newAdsRewardsListCmd(), newAdsRewardsShowCmd())
	return cmd
}

// adReward is an entitlement or in-app currency ad reward. The API keeps them
// apart; the CLI lists them together.
type adReward struct {
	ID        string
	Type      string
	AdUnitID  string
	Mediator  string
	Reward    string
	CreatedAt int64
	UpdatedAt int64
	Raw       any
}

func entitlementAdReward(r api.EntitlementAdReward) adReward {
	return adReward{
		ID:        r.ID,
		Type:      "entitlement",
		AdUnitID:  r.AdUnitID,
		Mediator:  string(r.Mediator),
		Reward:    r.EntitlementID + " for " + formatRewardDuration(r.DurationSeconds),
		CreatedAt: r.CreatedAt,
		UpdatedAt: r.UpdatedAt,
		Raw:       r,
	}
}

// formatRewardDuration prints Go duration syntax, the same as --duration takes:
// 3600 -> "1h", 1859 -> "30m59s".
func formatRewardDuration(seconds int) string {
	s := (time.Duration(seconds) * time.Second).String()
	if strings.HasSuffix(s, "m0s") {
		s = strings.TrimSuffix(s, "0s")
	}
	if strings.HasSuffix(s, "h0m") {
		s = strings.TrimSuffix(s, "0m")
	}
	return s
}

func currencyAdReward(r api.VirtualCurrencyAdReward) adReward {
	return adReward{
		ID:        r.ID,
		Type:      "currency",
		AdUnitID:  r.AdUnitID,
		Mediator:  string(r.Mediator),
		Reward:    strconv.Itoa(r.Amount) + " " + r.VirtualCurrencyCode,
		CreatedAt: r.CreatedAt,
		UpdatedAt: r.UpdatedAt,
		Raw:       r,
	}
}

// listAdRewards fetches every reward of both kinds. A project has at most 100
// ad rewards, so the list stays small.
func listAdRewards(ctx context.Context, client *api.Client, projectID string) ([]adReward, error) {
	entitlementRewards, err := client.Ads.EntitlementRewards(ctx, projectID, api.ListOptions{All: true})
	if err != nil {
		return nil, err
	}
	currencyRewards, err := client.Ads.CurrencyRewards(ctx, projectID, api.ListOptions{All: true})
	if err != nil {
		return nil, err
	}
	rewards := make([]adReward, 0, len(entitlementRewards.Items)+len(currencyRewards.Items))
	for _, r := range entitlementRewards.Items {
		rewards = append(rewards, entitlementAdReward(r))
	}
	for _, r := range currencyRewards.Items {
		rewards = append(rewards, currencyAdReward(r))
	}
	return rewards, nil
}

func getAdReward(ctx context.Context, client *api.Client, projectID, id string) (adReward, error) {
	switch {
	case strings.HasPrefix(id, "adrwent"):
		r, err := client.Ads.EntitlementReward(ctx, projectID, id)
		if err != nil {
			return adReward{}, err
		}
		return entitlementAdReward(*r), nil
	case strings.HasPrefix(id, "adrwvc"):
		r, err := client.Ads.CurrencyReward(ctx, projectID, id)
		if err != nil {
			return adReward{}, err
		}
		return currencyAdReward(*r), nil
	}
	return adReward{}, usageError{fmt.Errorf("%q is not an ad reward ID; ad reward IDs start with adrwent or adrwvc", id)}
}

func newAdsRewardsListCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List ad rewards",
		Long: `Lists the project's entitlement and in-app currency ad rewards in one table.
A project has at most 100 ad rewards, so the list is never paginated.`,
		Example: `  rc ads rewards list
  rc ads rewards list --json | jq -r '.data.items[] | select(.object == "entitlement_ad_reward") | .id'`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			rt := RuntimeFrom(cmd.Context())
			projectID, err := requireProject(rt)
			if err != nil {
				return err
			}
			client, err := rt.API()
			if err != nil {
				return err
			}
			rewards, err := listAdRewards(cmd.Context(), client, projectID)
			if err != nil {
				return err
			}
			rows := make([][]string, 0, len(rewards))
			items := make([]any, 0, len(rewards))
			for _, r := range rewards {
				rows = append(rows, []string{r.ID, r.Type, r.AdUnitID, r.Reward})
				items = append(items, r.Raw)
			}
			return rt.Out.RenderTable(output.Table{
				Columns:    []string{"ID", "TYPE", "AD UNIT", "REWARD"},
				Rows:       rows,
				Raw:        map[string]any{"items": items},
				Empty:      "no ad rewards",
				Pagination: &output.Pagination{},
			})
		},
	}
}

func newAdsRewardsShowCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "show [id]",
		Short: "Show an ad reward",
		Long:  `Shows an ad reward's ad unit and what it gives. Omit the ID in a terminal to pick from a list.`,
		Example: `  rc ads rewards show adrwent3f9a1c2e7b4d8f60
  rc ads rewards show                 # pick interactively`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			rt := RuntimeFrom(cmd.Context())
			projectID, err := requireProject(rt)
			if err != nil {
				return err
			}
			client, err := rt.API()
			if err != nil {
				return err
			}
			id, err := requireID(rt, argAt(args, 0), "ad reward", func() ([]PickerItem, error) {
				rewards, err := listAdRewards(cmd.Context(), client, projectID)
				if err != nil {
					return nil, err
				}
				items := make([]PickerItem, 0, len(rewards))
				for _, r := range rewards {
					items = append(items, PickerItem{ID: r.ID, Label: r.Reward + " · " + r.AdUnitID})
				}
				return items, nil
			})
			if err != nil {
				return err
			}
			r, err := getAdReward(cmd.Context(), client, projectID, id)
			if err != nil {
				return err
			}
			return rt.Out.RenderCard(output.Card{
				Title: "Ad reward " + r.ID,
				Raw:   r.Raw,
				Sections: []output.CardSection{{Lines: []output.CardLine{
					{Key: "Type", Value: r.Type},
					{Key: "Reward", Value: r.Reward},
					{Key: "Ad unit", Value: r.AdUnitID},
					{Key: "Mediator", Value: r.Mediator},
					{Key: "Created", Value: formatMillis(r.CreatedAt)},
					{Key: "Updated", Value: formatMillis(r.UpdatedAt)},
				}}},
			})
		},
	}
}

func newAdsStatusCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "status",
		Short: "Check whether your ads setup works",
		Long: `Shows the ads setup of each app, the AdMob connection with its SSV callback
URL, integration warnings, and the latest sandbox ad events in the project.

A section that can't load (for example, when the API key lacks a permission)
says why, and the other sections still show. --json adds a <section>_error
field for it.`,
		Example: `  rc ads status
  rc ads status --json | jq '.data.integration_warnings.items[] | {severity, title}'`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			rt := RuntimeFrom(cmd.Context())
			projectID, err := requireProject(rt)
			if err != nil {
				return err
			}
			client, err := rt.API()
			if err != nil {
				return err
			}
			ctx := cmd.Context()
			onboarding, onboardingErr := client.Ads.Onboarding(ctx, projectID)
			if onboardingErr != nil && failsEverySection(onboardingErr) {
				return onboardingErr
			}
			admob, admobErr := client.Ads.AdMobConnection(ctx, projectID)
			warnings, warningsErr := client.Ads.IntegrationWarnings(ctx, projectID)
			events, eventsErr := client.Ads.SandboxEvents(ctx, projectID, adsSandboxEventsShown)
			if onboardingErr != nil && admobErr != nil && warningsErr != nil && eventsErr != nil {
				return onboardingErr
			}

			raw := map[string]any{}
			addSection := func(key string, value any, err error) {
				raw[key] = value
				if err != nil {
					raw[key+"_error"] = err.Error()
				}
			}
			addSection("apps", onboarding, onboardingErr)
			addSection("admob_connection", admob, admobErr)
			addSection("integration_warnings", warnings, warningsErr)
			addSection("sandbox_events", events, eventsErr)

			appNames := map[string]string{}
			if !rt.Out.IsJSON() && onboarding != nil && len(onboarding.Items) > 0 {
				if apps, err := client.Apps.List(ctx, projectID, api.ListOptions{All: true}); err == nil {
					for _, a := range apps.Items {
						appNames[a.ID] = a.Name
					}
				}
			}

			card := output.Card{
				Title: "Ads status",
				Raw:   raw,
				Sections: []output.CardSection{
					adsAppsSection(onboarding, onboardingErr, appNames),
					adMobSection(admob, admobErr),
					adsWarningsSection(warnings, warningsErr),
					adsSandboxEventsSection(events, eventsErr),
				},
			}
			if err := rt.Out.RenderCard(card); err != nil {
				return err
			}
			rt.Out.Blank()
			rt.Out.Hint("Open the Ads dashboard: " + dashboardURL(projectID, "ads"))
			return nil
		},
	}
}

// failsEverySection reports errors that the other sections would hit too: a
// bad credential, an unknown project, or no connection.
func failsEverySection(err error) bool {
	var apiErr *api.APIError
	if !errors.As(err, &apiErr) {
		return true
	}
	return apiErr.Status == http.StatusUnauthorized || apiErr.Status == http.StatusNotFound
}

func couldNotLoad(err error) string {
	return "couldn't load: " + err.Error()
}

func humanEnum[T ~string](v T) string {
	return strings.ReplaceAll(string(v), "_", " ")
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

func adMobSection(c *api.AdMobConnection, err error) output.CardSection {
	s := output.CardSection{Heading: "AdMob"}
	if err != nil {
		s.Empty = couldNotLoad(err)
		return s
	}
	s.Lines = []output.CardLine{{Key: "Status", Value: humanEnum(c.Status)}}
	if c.PublisherID != nil {
		s.Lines = append(s.Lines, output.CardLine{Key: "Publisher ID", Value: *c.PublisherID})
	}
	s.Lines = append(s.Lines, output.CardLine{Key: "SSV callback URL", Value: c.SsvCallbackURL})
	return s
}

func adsAppsSection(page *api.Page[api.AdsOnboardingApp], err error, names map[string]string) output.CardSection {
	s := output.CardSection{Heading: "Apps", Empty: "no apps that support ad tracking"}
	if err != nil {
		s.Empty = couldNotLoad(err)
		return s
	}
	if len(page.Items) == 0 {
		return s
	}
	tab := &output.CardTable{Columns: []string{"APP ID", "NAME", "SETUP", "SDK", "SANDBOX EVENTS", "PRODUCTION EVENTS"}}
	for _, a := range page.Items {
		sdk := "—"
		if a.DetectedSdk != nil && a.DetectedSdk.SdkVersion != nil {
			sdk = *a.DetectedSdk.SdkVersion
		}
		tab.Rows = append(tab.Rows, []string{
			a.AppID,
			nonEmpty(names[a.AppID], "—"),
			humanEnum(a.OnboardingStatus),
			sdk,
			yesNo(a.HasRecentSandboxEvents),
			yesNo(a.HasRecentProductionEvents),
		})
	}
	s.Table = tab
	return s
}

func adsWarningsSection(page *api.Page[api.AdIntegrationWarning], err error) output.CardSection {
	s := output.CardSection{Heading: "Warnings", Empty: "no warnings"}
	if err != nil {
		s.Empty = couldNotLoad(err)
		return s
	}
	for _, w := range page.Items {
		s.Lines = append(s.Lines,
			output.CardLine{Key: string(w.Severity), Value: w.Title},
			output.CardLine{Value: w.Message},
		)
	}
	return s
}

func adsSandboxEventsSection(page *api.Page[api.AdSandboxEvent], err error) output.CardSection {
	s := output.CardSection{Heading: "Recent sandbox events", Empty: "no recent sandbox events"}
	if err != nil {
		s.Empty = couldNotLoad(err)
		return s
	}
	if len(page.Items) == 0 {
		return s
	}
	tab := &output.CardTable{Columns: []string{"TIME (UTC)", "EVENT", "FORMAT", "PLACEMENT", "PLATFORM", "REVENUE (USD)"}}
	for _, e := range page.Items {
		revenue := "—"
		if e.RevenueInUsd != nil {
			revenue = strconv.FormatFloat(*e.RevenueInUsd, 'f', -1, 64)
		}
		tab.Rows = append(tab.Rows, []string{
			time.UnixMilli(e.OccurredAt).UTC().Format("2006-01-02 15:04"),
			humanEnum(e.Type),
			nonEmpty(derefStr(e.AdFormat), "—"),
			nonEmpty(derefStr(e.Placement), "—"),
			nonEmpty(derefStr(e.Platform), "—"),
			revenue,
		})
	}
	s.Table = tab
	return s
}
