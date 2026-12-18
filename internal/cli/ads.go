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
	cmd := filteredList(ListAdUnitsBinding, func(t operationTarget, o api.ListOptions) (*api.Page[api.AdUnit], error) {
		opts.ListOptions = o
		return t.client.Ads.Units(t.Ctx, t.project, opts)
	})
	cmd.Command.Args = cobra.NoArgs
	cmd.Command.Short = "List ad units"
	cmd.Command.Long = `Lists the project's ad units with their format and mediation platform.`
	cmd.Command.Example = `  rc ads units list
  rc ads units list --name level --ad-format rewarded --ad-format rewarded_interstitial
  rc ads units list --json | jq -r '.data.items[].id'`
	cmd.Command.Flags().StringVar(&opts.Name, "name", "", "only ad units whose name contains this text, ignoring case")
	cmd.Command.Flags().StringSliceVar(&opts.Format, "ad-format", nil, "only these formats: app_open, banner, interstitial, native, rewarded, rewarded_interstitial, other (repeatable)")
	cmd.Command.Flags().StringSliceVar(&opts.Mediator, "mediator", nil, "only these mediation platforms: admob (repeatable)")
	cmd.Table = func(items []api.AdUnit) (output.Table, error) {
		rows := make([][]string, 0, len(items))
		for _, u := range items {
			rows = append(rows, []string{u.ID, u.DisplayName, string(u.AdFormat), string(u.Mediator)})
		}
		return output.Table{
			Columns: []string{"ID", "NAME", "FORMAT", "MEDIATOR"},
			Rows:    rows,
			Empty:   "no ad units",
		}, nil
	}
	ListAdUnitsFlags{
		DisplayName: Handwritten("name"),
		Mediator:    Handwritten("mediator"),
		AdFormat:    Handwritten("ad-format"),
	}.Register(cmd.Command)
	return cmd.Command
}

func newAdsUnitsRefreshCmd() *cobra.Command {
	op := RefreshAdUnitsBinding
	refresh := op.Call
	op.Call = func(t operationTarget, args []string, input struct{}) (*api.ListAdUnits, error) {
		result, err := refresh(t, args, input)
		var apiErr *api.APIError
		if errors.As(err, &apiErr) && apiErr.Status == http.StatusUnprocessableEntity {
			return nil, WithHint(err, "Check the AdMob connection: "+dashboardURL(t.project, "integrations"))
		}
		return result, err
	}
	cmd := bindOperation("refresh", op, operationPolicy{unconfirmedWrite: true})
	cmd.Command.Short = "Sync ad units from AdMob now"
	cmd.Command.Long = `Syncs the project's ad units from AdMob. Use it when an ad unit you just
created in AdMob is missing from rc ads units list.`
	cmd.Command.Example = `  rc ads units refresh`
	cmd.Render = func(t operationTarget, _ *api.ListAdUnits) error {
		t.Out.Success("Refreshed ad units from AdMob")
		return t.Out.Render(map[string]any{"ok": true})
	}
	return cmd.Command
}

func newAdsRewardsCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "rewards",
		Short: "Manage ad rewards",
		Long: `An ad reward gives a customer an entitlement for a while, or an amount of
in-app currency, after they watch a rewarded ad.`,
	}
	cmd.AddCommand(newAdsRewardsListCmd(), newAdsRewardsShowCmd(), newAdsRewardsCreateCmd(), newAdsRewardsUpdateCmd(), newAdsRewardsDeleteCmd())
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

// isEntitlementAdReward tells the two reward kinds apart by ID prefix.
func isEntitlementAdReward(id string) (bool, error) {
	switch {
	case strings.HasPrefix(id, "adrwent"):
		return true, nil
	case strings.HasPrefix(id, "adrwvc"):
		return false, nil
	}
	return false, usageError{fmt.Errorf("%q is not an ad reward ID; ad reward IDs start with adrwent or adrwvc", id)}
}

func getAdReward(ctx context.Context, client *api.Client, projectID, id string) (adReward, error) {
	isEntitlement, err := isEntitlementAdReward(id)
	if err != nil {
		return adReward{}, err
	}
	if isEntitlement {
		r, err := client.Ads.EntitlementReward(ctx, projectID, id)
		if err != nil {
			return adReward{}, err
		}
		return entitlementAdReward(*r), nil
	}
	r, err := client.Ads.CurrencyReward(ctx, projectID, id)
	if err != nil {
		return adReward{}, err
	}
	return currencyAdReward(*r), nil
}

func adRewardPickerItems(ctx context.Context, client *api.Client, projectID string) ([]PickerItem, error) {
	rewards, err := listAdRewards(ctx, client, projectID)
	if err != nil {
		return nil, err
	}
	items := make([]PickerItem, 0, len(rewards))
	for _, r := range rewards {
		items = append(items, PickerItem{ID: r.ID, Label: r.Reward + " · " + r.AdUnitID})
	}
	return items, nil
}

func rewardedAdUnitPickerItems(ctx context.Context, client *api.Client, projectID string) ([]PickerItem, error) {
	opts := api.AdUnitListOptions{ListOptions: pickerListOptions, Format: []string{"rewarded", "rewarded_interstitial"}}
	page, err := pickerPage(client.Ads.Units(ctx, projectID, opts))
	if err != nil {
		return nil, err
	}
	items := make([]PickerItem, len(page.Items))
	for i, u := range page.Items {
		items[i] = PickerItem{ID: u.ID, Label: fmt.Sprintf("%s  (%s)", u.DisplayName, u.ID)}
	}
	return items, nil
}

// The reward pickers leave out archived entitlements and currencies, like the
// dashboard does.
func activeEntitlementPickerItems(ctx context.Context, client *api.Client, projectID string) ([]PickerItem, error) {
	page, err := pickerPage(client.Entitlements.List(ctx, projectID, pickerListOptions))
	if err != nil {
		return nil, err
	}
	var items []PickerItem
	for _, e := range page.Items {
		if e.State == api.EntitlementStateActive {
			items = append(items, entitlementPickerItem(e))
		}
	}
	return items, nil
}

func activeCurrencyPickerItems(ctx context.Context, client *api.Client, projectID string) ([]PickerItem, error) {
	page, err := pickerPage(client.Currencies.List(ctx, projectID, pickerListOptions))
	if err != nil {
		return nil, err
	}
	var items []PickerItem
	for _, c := range page.Items {
		if c.State == api.VirtualCurrencyStateActive {
			items = append(items, PickerItem{ID: c.Code, Label: fmt.Sprintf("%s  (%s)", c.Name, c.Code)})
		}
	}
	return items, nil
}

func adRewardCard(r adReward) output.Card {
	return output.Card{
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
	}
}

func newAdsRewardsListCmd() *cobra.Command {
	return &cobra.Command{
		Annotations: withOperations(nil, "list-entitlement-ad-rewards", "list-virtual-currency-ad-rewards"),
		Use:         "list",
		Short:       "List ad rewards",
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
		Annotations: withOperations(nil, "get-entitlement-ad-reward", "get-virtual-currency-ad-reward"),
		Use:         "show [id]",
		Short:       "Show an ad reward",
		Long:        `Shows an ad reward's ad unit and what it gives. Omit the ID in a terminal to pick from a list.`,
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
				return adRewardPickerItems(cmd.Context(), client, projectID)
			})
			if err != nil {
				return err
			}
			r, err := getAdReward(cmd.Context(), client, projectID, id)
			if err != nil {
				return err
			}
			return rt.Out.RenderCard(adRewardCard(r))
		},
	}
}

func newAdsRewardsCreateCmd() *cobra.Command {
	var adUnit, entitlement, currency string
	var duration time.Duration
	var amount int
	cmd := &cobra.Command{
		Use:   "create",
		Short: "Create an ad reward",
		Long: `Creates an ad reward for a rewarded ad unit. Pass --entitlement and
--duration to give an entitlement for a while, or --currency and --amount to
give in-app currency. Customers get it the next time they watch the ad.

In a terminal, a missing ad unit, entitlement or currency opens a picker.`,
		Example: `  rc ads rewards create --ad-unit ca-app-pub-123/456 --entitlement premium --duration 1h
  rc ads rewards create --ad-unit ca-app-pub-123/456 --currency GEMS --amount 10`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			rt := RuntimeFrom(cmd.Context())
			flags := cmd.Flags()
			isEntitlement := flags.Changed("entitlement") || flags.Changed("duration")
			isCurrency := flags.Changed("currency") || flags.Changed("amount")
			switch {
			case isEntitlement == isCurrency:
				return usageError{errors.New("pass --entitlement and --duration for an entitlement reward, or --currency and --amount for an in-app currency reward")}
			case isEntitlement && !flags.Changed("duration"):
				return usageError{errors.New("--duration is required for an entitlement reward, e.g. --duration 1h")}
			case isCurrency && !flags.Changed("amount"):
				return usageError{errors.New("--amount is required for an in-app currency reward")}
			}
			projectID, err := requireProject(rt)
			if err != nil {
				return err
			}
			client, err := rt.API()
			if err != nil {
				return err
			}
			ctx := cmd.Context()
			adUnit, err = requireID(rt, adUnit, "ad unit", func() ([]PickerItem, error) {
				return rewardedAdUnitPickerItems(ctx, client, projectID)
			})
			if err != nil {
				return err
			}
			var reward adReward
			if isEntitlement {
				entitlement, err = requireID(rt, entitlement, "entitlement", func() ([]PickerItem, error) {
					return activeEntitlementPickerItems(ctx, client, projectID)
				})
				if err != nil {
					return err
				}
				r, err := client.Ads.CreateEntitlementReward(ctx, projectID, api.CreateEntitlementAdRewardRequest{
					AdUnitID:        adUnit,
					EntitlementID:   entitlement,
					DurationSeconds: int(duration / time.Second),
					Mediator:        api.CreateEntitlementAdRewardRequestMediatorAdmob,
				})
				if err != nil {
					return err
				}
				reward = entitlementAdReward(*r)
			} else {
				currency, err = requireID(rt, currency, "in-app currency", func() ([]PickerItem, error) {
					return activeCurrencyPickerItems(ctx, client, projectID)
				})
				if err != nil {
					return err
				}
				r, err := client.Ads.CreateCurrencyReward(ctx, projectID, api.CreateVirtualCurrencyAdRewardRequest{
					AdUnitID:            adUnit,
					VirtualCurrencyCode: currency,
					Amount:              amount,
					Mediator:            api.CreateVirtualCurrencyAdRewardRequestMediatorAdmob,
				})
				if err != nil {
					return err
				}
				reward = currencyAdReward(*r)
			}
			rt.Out.Success("Created ad reward " + reward.ID)
			return rt.Out.RenderCard(adRewardCard(reward))
		},
	}
	cmd.Flags().StringVar(&adUnit, "ad-unit", "", "ID of a rewarded ad unit (see rc ads units list)")
	cmd.Flags().StringVar(&entitlement, "entitlement", "", "entitlement ID or lookup key to give")
	cmd.Flags().DurationVar(&duration, "duration", 0, "how long the entitlement lasts, at least 30m (e.g. 1h, 24h)")
	cmd.Flags().StringVar(&currency, "currency", "", "code of the in-app currency to give")
	cmd.Flags().IntVar(&amount, "amount", 0, "amount of in-app currency to give per ad")
	CreateEntitlementAdRewardFlags{
		Mediator:        Handwritten(),
		AdUnitID:        Handwritten("ad-unit"),
		EntitlementID:   Handwritten("entitlement"),
		DurationSeconds: Handwritten("duration"),
	}.Register(cmd)
	CreateVirtualCurrencyAdRewardFlags{
		Mediator:            Handwritten(),
		AdUnitID:            Handwritten("ad-unit"),
		VirtualCurrencyCode: Handwritten("currency"),
		Amount:              Handwritten("amount"),
	}.Register(cmd)
	return cmd
}

func newAdsRewardsUpdateCmd() *cobra.Command {
	var entitlement, currency string
	var duration time.Duration
	var amount int
	cmd := &cobra.Command{
		Use:         "update [id]",
		Annotations: requiresConfirmation(),
		Short:       "Update an ad reward",
		Long: `Changes what an ad reward gives. Only the flags you pass change. Entitlement
rewards take --entitlement and --duration; in-app currency rewards take
--currency and --amount. The ad unit can't change: delete the reward and
create a new one.

Customers get the new reward the next time they watch the ad.

Confirmation: prompts under TTY; pass --yes to skip. Required under --no-input.`,
		Example: `  rc ads rewards update adrwent3f9a1c2e7b4d8f60 --duration 2h --yes
  rc ads rewards update adrwvc3f9a1c2e7b4d8f60 --amount 20 --yes`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			rt := RuntimeFrom(cmd.Context())
			flags := cmd.Flags()
			if !flags.Changed("entitlement") && !flags.Changed("duration") && !flags.Changed("currency") && !flags.Changed("amount") {
				return usageError{errors.New("nothing to update: pass --entitlement, --duration, --currency or --amount")}
			}
			projectID, err := requireProject(rt)
			if err != nil {
				return err
			}
			client, err := rt.API()
			if err != nil {
				return err
			}
			ctx := cmd.Context()
			id, err := requireID(rt, argAt(args, 0), "ad reward", func() ([]PickerItem, error) {
				return adRewardPickerItems(ctx, client, projectID)
			})
			if err != nil {
				return err
			}
			isEntitlement, err := isEntitlementAdReward(id)
			if err != nil {
				return err
			}
			if isEntitlement && (flags.Changed("currency") || flags.Changed("amount")) {
				return usageError{errors.New("an entitlement reward takes --entitlement and --duration")}
			}
			if !isEntitlement && (flags.Changed("entitlement") || flags.Changed("duration")) {
				return usageError{errors.New("an in-app currency reward takes --currency and --amount")}
			}
			// Confirm before reading the reward, so an edit made while the
			// prompt is open isn't overwritten with the old values.
			if err := confirmOrAbort(rt, fmt.Sprintf("Update ad reward %q?", id)); err != nil {
				return err
			}
			var reward adReward
			if isEntitlement {
				current, err := client.Ads.EntitlementReward(ctx, projectID, id)
				if err != nil {
					return err
				}
				body := api.UpdateEntitlementAdRewardRequest{EntitlementID: current.EntitlementID, DurationSeconds: current.DurationSeconds}
				if flags.Changed("entitlement") {
					body.EntitlementID = entitlement
				}
				if flags.Changed("duration") {
					body.DurationSeconds = int(duration / time.Second)
				}
				r, err := client.Ads.UpdateEntitlementReward(ctx, projectID, id, body)
				if err != nil {
					return err
				}
				reward = entitlementAdReward(*r)
			} else {
				current, err := client.Ads.CurrencyReward(ctx, projectID, id)
				if err != nil {
					return err
				}
				body := api.UpdateVirtualCurrencyAdRewardRequest{VirtualCurrencyCode: current.VirtualCurrencyCode, Amount: current.Amount}
				if flags.Changed("currency") {
					body.VirtualCurrencyCode = currency
				}
				if flags.Changed("amount") {
					body.Amount = amount
				}
				r, err := client.Ads.UpdateCurrencyReward(ctx, projectID, id, body)
				if err != nil {
					return err
				}
				reward = currencyAdReward(*r)
			}
			rt.Out.Success("Updated ad reward " + reward.ID)
			return rt.Out.RenderCard(adRewardCard(reward))
		},
	}
	cmd.Flags().StringVar(&entitlement, "entitlement", "", "new entitlement ID or lookup key")
	cmd.Flags().DurationVar(&duration, "duration", 0, "new entitlement duration, at least 30m (e.g. 1h, 24h)")
	cmd.Flags().StringVar(&currency, "currency", "", "new in-app currency code")
	cmd.Flags().IntVar(&amount, "amount", 0, "new amount of in-app currency per ad")
	UpdateEntitlementAdRewardFlags{EntitlementID: Handwritten("entitlement"), DurationSeconds: Handwritten("duration")}.Register(cmd)
	UpdateVirtualCurrencyAdRewardFlags{VirtualCurrencyCode: Handwritten("currency"), Amount: Handwritten("amount")}.Register(cmd)
	return cmd
}

func newAdsRewardsDeleteCmd() *cobra.Command {
	return &cobra.Command{
		Use:         "delete [id]",
		Annotations: withOperations(requiresConfirmation(), "delete-entitlement-ad-reward", "delete-virtual-currency-ad-reward"),
		Short:       "Delete an ad reward",
		Long: `Deletes an ad reward. Customers stop getting it when they watch the ad.

Reversibility: irreversible. Create the reward again with rc ads rewards create.

Confirmation: prompts under TTY; pass --yes to skip. Required under --no-input.`,
		Example: `  rc ads rewards delete adrwent3f9a1c2e7b4d8f60 --yes`,
		Args:    cobra.MaximumNArgs(1),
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
			ctx := cmd.Context()
			id, err := requireID(rt, argAt(args, 0), "ad reward", func() ([]PickerItem, error) {
				return adRewardPickerItems(ctx, client, projectID)
			})
			if err != nil {
				return err
			}
			isEntitlement, err := isEntitlementAdReward(id)
			if err != nil {
				return err
			}
			if err := confirmOrAbort(rt, fmt.Sprintf("Delete ad reward %q?", id)); err != nil {
				return err
			}
			if isEntitlement {
				err = client.Ads.DeleteEntitlementReward(ctx, projectID, id)
			} else {
				err = client.Ads.DeleteCurrencyReward(ctx, projectID, id)
			}
			if err != nil {
				return err
			}
			rt.Out.Success("Deleted " + id)
			return rt.Out.Render(map[string]any{"ok": true, "id": id})
		},
	}
}

func newAdsStatusCmd() *cobra.Command {
	cmd := &cobra.Command{
		Annotations: withOperations(nil, "list-ads-onboarding", "get-admob-connection", "list-ad-integration-warnings"),
		Use:         "status",
		Short:       "Check whether your ads setup works",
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
	ListAdSandboxEventsFlags{Limit: Handwritten()}.Register(cmd)
	return cmd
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
