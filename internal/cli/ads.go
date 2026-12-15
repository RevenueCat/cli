package cli

import (
	"errors"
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
		Short: "Check your ad monetization setup",
		Long: `RevenueCat Ads tracks the ads your app shows (impressions, clicks and ad
revenue) and can grant rewards for rewarded ads.`,
		Example: `  rc ads status`,
	}
	cmd.AddCommand(newAdsStatusCmd())
	return cmd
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
