package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/revenuecat/cli/internal/api"
	"github.com/revenuecat/cli/internal/output"
	"github.com/revenuecat/cli/internal/tui"
)

func newAudiencesCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "audiences",
		Aliases: []string{"audience"},
		Short:   "Manage Audiences (saved customer segments)",
		Long: `An Audience is a saved customer segment defined by membership rules, such as
country, platform, or custom attributes. Targeting rules and experiments use
Audiences to decide who they apply to.`,
		Example: `  rc audiences list
  rc audiences show aud_abc --stats --usage`,
	}
	cmd.AddCommand(
		newAudiencesListCmd(),
		newAudiencesShowCmd(),
		newAudienceFiltersCmd(),
		newAudiencePreviewCmd(),
		newAudienceCreateCmd(),
		newAudienceUpdateCmd(),
	)
	return cmd
}

func audienceTarget(cmd *cobra.Command) (*Runtime, *api.Client, string, error) {
	rt := RuntimeFrom(cmd.Context())
	project, err := requireProject(rt)
	if err != nil {
		return nil, nil, "", err
	}
	client, err := rt.API()
	return rt, client, project, err
}

func newAudiencesListCmd() *cobra.Command {
	return &cobra.Command{
		Annotations: withOperations(nil, "list-audiences"),
		Use:         "list",
		Short:       "List Audiences",
		Long:        `Lists the project's Audiences with their membership rules.`,
		Example: `  rc audiences list
  rc audiences list --json | jq '.data.items[] | {id, name}'`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			rt, client, projectID, err := audienceTarget(cmd)
			if err != nil {
				return err
			}
			page, err := client.Audiences.List(cmd.Context(), projectID)
			if err != nil {
				return err
			}

			if rt.CanPrompt() {
				items := make([]tui.BrowserItem, len(page.Items))
				for i, a := range page.Items {
					items[i] = audienceToItem(projectID, a)
				}
				return tui.RunBrowserTable("Audiences", []string{"ID", "NAME", "RULES"}, items)
			}

			rows := make([][]string, 0, len(page.Items))
			for _, a := range page.Items {
				rows = append(rows, []string{a.ID, a.Name, audienceRulesSummary(a.Rules), formatMillis(int64(a.CreatedAt))})
			}
			// The audiences endpoint returns every audience in one response, so there are no paging flags.
			return renderList(rt, page, output.Table{
				Columns: []string{"ID", "NAME", "RULES", "CREATED"},
				Rows:    rows,
			})
		},
	}
}

func newAudiencesShowCmd() *cobra.Command {
	var stats, sample, usage bool
	cmd := &cobra.Command{
		Annotations: withOperations(nil, "get-audience"),
		Use:         "show [id]",
		Short:       "Show an Audience",
		Long: `Shows an Audience's membership rules. Add --stats for its size and revenue,
--sample for a sample of matching customers, and --usage for the targeting
rules and experiments that use it. Omit the ID in a terminal to pick from a list.`,
		Example: `  rc audiences show aud_abc
  rc audiences show aud_abc --stats --sample
  rc audiences show aud_abc --usage --json`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			rt, client, projectID, err := audienceTarget(cmd)
			if err != nil {
				return err
			}
			audienceID, err := requireID(rt, argAt(args, 0), "audience", func() ([]PickerItem, error) {
				return audiencePickerItems(cmd.Context(), client, projectID)
			})
			if err != nil {
				return err
			}

			var expand []api.AudienceExpand
			if stats {
				expand = append(expand, api.AudienceExpandStats)
			}
			if sample {
				expand = append(expand, api.AudienceExpandCustomerSample)
			}
			if usage {
				expand = append(expand, api.AudienceExpandUsedBy)
			}
			a, err := client.Audiences.Get(cmd.Context(), projectID, audienceID, expand...)
			if err != nil {
				return err
			}
			return rt.Out.RenderCard(audienceCard(projectID, a))
		},
	}
	cmd.Flags().BoolVar(&stats, "stats", false, "include size and revenue stats")
	cmd.Flags().BoolVar(&sample, "sample", false, "include a sample of matching customers")
	cmd.Flags().BoolVar(&usage, "usage", false, "include the targeting rules and experiments that use the Audience")
	return cmd
}

func audienceCard(projectID string, a *api.Audience) output.Card {
	card := output.Card{
		Title:    a.Name,
		Subtitle: fmt.Sprintf("%s · created %s", a.ID, nonEmpty(formatMillis(int64(a.CreatedAt)), "—")),
		Raw:      a,
	}

	rules := output.CardSection{Heading: "Rules", Empty: "matches every customer"}
	for i, group := range audienceGroupSummaries(a.Rules) {
		key := "match"
		if i > 0 {
			key = "or"
		}
		rules.Lines = append(rules.Lines, output.CardLine{Key: key, Value: group})
	}
	card.Sections = append(card.Sections, rules)

	addAudiencePreview(&card, a.Stats, a.CustomerSample)
	if a.UsedBy != nil {
		section := output.CardSection{Heading: "Used by", Empty: "not used by any targeting rule or experiment"}
		if len(a.UsedBy.TargetingRules)+len(a.UsedBy.Experiments) > 0 {
			tab := &output.CardTable{Columns: []string{"TYPE", "ID", "NAME", "STATE"}}
			for _, r := range a.UsedBy.TargetingRules {
				tab.Rows = append(tab.Rows, []string{"Targeting rule", r.ID, r.DisplayName, string(r.State)})
			}
			for _, e := range a.UsedBy.Experiments {
				tab.Rows = append(tab.Rows, []string{"Experiment", e.ID, e.DisplayName, string(e.Status)})
			}
			section.Table = tab
		}
		card.Sections = append(card.Sections, section)
	}

	card.Sections = append(card.Sections, output.CardSection{Heading: "Dashboard", Lines: []output.CardLine{
		{Key: "url", Value: audienceDashboardURL(projectID, *a)},
	}})
	return card
}

// audienceGroupSummaries returns one summary per OR'd group. Like the API, it
// skips groups with no conditions, so an empty result means every customer.
func audienceGroupSummaries(rules api.AudienceRules) []string {
	var groups []string
	for _, group := range rules.Groups {
		if len(group.Conditions) > 0 {
			groups = append(groups, audienceGroupSummary(group))
		}
	}
	return groups
}

// audienceRulesSummary is the one-line form for tables: groups are OR'd,
// conditions within a group are AND'd.
func audienceRulesSummary(rules api.AudienceRules) string {
	groups := audienceGroupSummaries(rules)
	switch len(groups) {
	case 0:
		return "everyone"
	case 1:
		return groups[0]
	}
	return "(" + strings.Join(groups, ") or (") + ")"
}

// audienceRuleLines puts each OR'd group on its own line under a Rules key, so
// long rules stay readable in cards and reviews. Unreadable rules give no lines.
func audienceRuleLines(raw json.RawMessage) []output.CardLine {
	rules, ok := api.ParseAudienceRules(raw)
	if !ok {
		return nil
	}
	groups := audienceGroupSummaries(rules)
	if len(groups) == 0 {
		return []output.CardLine{{Key: "Rules", Value: "everyone"}}
	}
	lines := []output.CardLine{{Key: "Rules", Value: groups[0]}}
	for _, group := range groups[1:] {
		lines = append(lines, output.CardLine{Value: "or " + group})
	}
	return lines
}

func audienceGroupSummary(group api.AudienceRuleGroup) string {
	conditions := make([]string, len(group.Conditions))
	for i, c := range group.Conditions {
		parts := []string{c.Field, string(c.Operator)}
		if v := derefStr(c.Value); v != "" {
			parts = append(parts, v)
		}
		if v := derefStr(c.Currency); v != "" {
			parts = append(parts, v)
		}
		conditions[i] = strings.Join(parts, " ")
	}
	return strings.Join(conditions, " and ")
}

func audienceDashboardURL(projectID string, a api.Audience) string {
	if a.CustomerListID == "" {
		return dashboardURL(projectID, "customer-lists")
	}
	return dashboardURL(projectID, "customer-lists", a.CustomerListID)
}

func audienceToItem(projectID string, a api.Audience) tui.BrowserItem {
	rules := audienceRulesSummary(a.Rules)
	return tui.BrowserItem{
		ID:     a.ID,
		Label:  a.Name,
		Meta:   rules,
		Row:    []string{a.ID, a.Name, rules},
		WebURL: audienceDashboardURL(projectID, a),
		Fields: []tui.BrowserField{
			{Key: "ID", Value: a.ID},
			{Key: "Name", Value: a.Name},
			{Key: "Rules", Value: rules},
			{Key: "Created", Value: formatMillis(int64(a.CreatedAt))},
		},
	}
}

func audiencePickerItems(ctx context.Context, client *api.Client, projectID string) ([]PickerItem, error) {
	page, err := client.Audiences.List(ctx, projectID)
	if err != nil {
		return nil, err
	}
	items := make([]PickerItem, len(page.Items))
	for i, a := range page.Items {
		items[i] = PickerItem{ID: a.ID, Label: a.Name}
	}
	return items, nil
}

func addAudiencePreview(card *output.Card, stats *api.AudiencePreviewStats, sample *[]api.AudienceSampleItem) {
	if stats != nil {
		heading := "Stats"
		if stats.IsApproximate {
			heading = "Stats (approximate)"
		}
		card.Sections = append(card.Sections, output.CardSection{Heading: heading, Lines: []output.CardLine{
			{Key: "customers", Value: fmt.Sprint(stats.TotalCustomers)},
			{Key: "active subscriptions", Value: fmt.Sprint(stats.ActiveSubscriptions)},
			{Key: "active trials", Value: fmt.Sprint(stats.ActiveTrials)},
			{Key: "revenue", Value: fmt.Sprintf("%.2f %s", stats.TotalRevenue, stats.Currency)},
		}})
	}

	if sample != nil {
		section := output.CardSection{Heading: "Sample customers", Empty: "no matching customers"}
		if len(*sample) > 0 {
			tab := &output.CardTable{Columns: []string{"APP USER ID", "STATUS", "TOTAL SPENT", "FIRST SEEN", "LAST SEEN", "LATEST PURCHASE"}}
			for _, c := range *sample {
				spent := "—"
				if c.TotalSpent != nil {
					spent = fmt.Sprintf("%.2f %s", *c.TotalSpent, c.Currency)
				}
				tab.Rows = append(tab.Rows, []string{c.AppUserID, c.Status, spent, formatMillisPtr(c.FirstSeenAt), formatMillisPtr(c.LastSeenAt), derefStr(c.LatestProductName)})
			}
			section.Table = tab
		}
		card.Sections = append(card.Sections, section)
	}
}

func newAudienceFiltersCmd() *cobra.Command {
	return &cobra.Command{
		Annotations: withOperations(nil, "get-audience-filter-options"),
		Use:         "filters <field>...",
		Short:       "Show known values for Audience rule fields",
		Long:        "Use the option ID as the condition value. Pass customAttribute for all known custom attributes or customAttribute:<key> for one.",
		Example:     "  rc audiences filters mediaSource customAttribute:plan",
		Args:        cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			rt, client, project, err := audienceTarget(cmd)
			if err != nil {
				return err
			}
			page, err := client.Audiences.FilterOptions(cmd.Context(), project, args)
			if err != nil {
				return err
			}
			var rows [][]string
			for _, field := range page.Items {
				for _, o := range field.Options {
					rows = append(rows, []string{field.Field, o.ID, o.DisplayName})
				}
				if field.CardinalityExceeded != nil && *field.CardinalityExceeded {
					rt.Out.Warn("Only some values are available for " + output.SanitizeLine(field.Field))
				}
			}
			return renderList(rt, page, output.Table{Columns: []string{"FIELD", "ID", "VALUE"}, Rows: rows, Empty: "no known values"})
		},
	}
}

const audienceConfigExample = `{"name":"Germany","rules":{"groups":[{"conditions":[{"field":"country","operator":"is","value":"DE"}]}]}}`

func newAudiencePreviewCmd() *cobra.Command {
	var config, sortBy, sortDirection string
	cmd := &cobra.Command{
		Annotations: withOperations(nil, "preview-audience"),
		Use:         "preview",
		Short:       "Preview Audience stats and sample customers without saving",
		Long:        "Pass rules in the same JSON as create. The name is optional and ignored.",
		Example:     "  echo '" + audienceConfigExample + "' | rc audiences preview --config -",
		Args:        cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			var params api.PreviewAudienceParams
			if cmd.Flags().Changed("sort-by") {
				field := api.PreviewAudienceParamsSortBy(sortBy)
				if !field.Valid() {
					return usageError{fmt.Errorf("invalid --sort-by %q", sortBy)}
				}
				params.SortBy = &field
			}
			if cmd.Flags().Changed("sort-direction") {
				direction := api.PreviewAudienceParamsSortDirection(sortDirection)
				if !direction.Valid() {
					return usageError{fmt.Errorf("--sort-direction must be asc or desc")}
				}
				params.SortDirection = &direction
			}
			var input api.UpdateAudienceRequest
			if err := readJSONConfigForRequest(config, &input, maxConfigBytes); err != nil {
				return err
			}
			if input.Rules == nil {
				return usageError{fmt.Errorf("preview requires rules in --config")}
			}
			rt, client, project, err := audienceTarget(cmd)
			if err != nil {
				return err
			}
			preview, err := client.Audiences.Preview(cmd.Context(), project, *input.Rules, &params)
			if err != nil {
				return err
			}
			card := output.Card{Title: "Audience preview", Raw: preview}
			addAudiencePreview(&card, &preview.Stats, &preview.CustomerSample)
			return rt.Out.RenderCard(card)
		},
	}
	cmd.Flags().StringVar(&config, "config", "", "JSON file with rules, or - for stdin")
	cmd.Flags().StringVar(&sortBy, "sort-by", "", "customer sample field (first_seen_at, last_seen_at, latest_auto_renew_intent, status, total_spent)")
	cmd.Flags().StringVar(&sortDirection, "sort-direction", "", "customer sample sort direction (asc or desc)")
	_ = cmd.MarkFlagRequired("config")
	return cmd
}

func newAudienceCreateCmd() *cobra.Command {
	var config string
	cmd := &cobra.Command{
		Annotations: withOperations(nil, "create-audience"),
		Use:         "create",
		Short:       "Save an Audience with a name and membership rules",
		Long:        "Customers match if all conditions in any group match. Check the same file with rc audiences preview before saving.",
		Example:     "  echo '" + audienceConfigExample + "' | rc audiences create --config -",
		Args:        cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			var input api.CreateAudienceRequest
			if err := readJSONConfigForRequest(config, &input, maxConfigBytes); err != nil {
				return err
			}
			rt, client, project, err := audienceTarget(cmd)
			if err != nil {
				return err
			}
			a, err := client.Audiences.Create(cmd.Context(), project, input)
			if err != nil {
				return err
			}
			rt.Out.Success("Created audience " + a.ID)
			return rt.Out.RenderCard(audienceCard(project, a))
		},
	}
	cmd.Flags().StringVar(&config, "config", "", "JSON file with name and rules, or - for stdin")
	_ = cmd.MarkFlagRequired("config")
	return cmd
}

func newAudienceUpdateCmd() *cobra.Command {
	var config string
	cmd := &cobra.Command{
		Use:         "update [id]",
		Short:       "Rename an Audience or replace its membership rules",
		Annotations: withOperations(requiresConfirmation(), "update-audience"),
		Long:        "Omitted fields stay unchanged. Replacing rules can change live targeting. Check usage with rc audiences show <id> --usage. Confirmation is required. Pass --yes when running non-interactively.",
		Example:     "  rc audiences update aud_abc --config audience.json --yes",
		Args:        cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			var input api.UpdateAudienceRequest
			if err := readJSONConfigForRequest(config, &input, maxConfigBytes); err != nil {
				return err
			}
			if input.Name == nil && input.Rules == nil {
				return usageError{fmt.Errorf("update requires name or rules in --config")}
			}
			rt, client, project, err := audienceTarget(cmd)
			if err != nil {
				return err
			}
			id, err := requireID(rt, argAt(args, 0), "audience", func() ([]PickerItem, error) { return audiencePickerItems(cmd.Context(), client, project) })
			if err != nil {
				return err
			}
			if err := confirmOrAbort(rt, fmt.Sprintf("Update audience %q? Changes to rules can affect live targeting.", id)); err != nil {
				return err
			}
			a, err := client.Audiences.Update(cmd.Context(), project, id, input)
			if err != nil {
				return err
			}
			rt.Out.Success("Updated audience " + a.ID)
			return rt.Out.RenderCard(audienceCard(project, a))
		},
	}
	cmd.Flags().StringVar(&config, "config", "", "JSON file with name or replacement rules, or - for stdin")
	_ = cmd.MarkFlagRequired("config")
	return cmd
}
