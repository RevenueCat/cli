package cli

import (
	"context"
	"fmt"
	"net/url"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/revenuecat/cli/internal/api"
	"github.com/revenuecat/cli/internal/output"
)

func newAuditCmd() *cobra.Command {
	var opts api.ListOptions
	var actors, actions []string
	cmd := &cobra.Command{
		Use:   "audit",
		Short: "List recent audit log entries",
		Long: `Lists audit log entries for the project, newest first. Each entry
records the actor, action type, and target.

Repeat --actor or --action to match any listed type. When both are set,
entries must match both filters. Filtering is local. Each call scans up
to 1,000 entries for --limit matches. Use --cursor with the same filters
to continue, even if there were no matches.`,
		Example: `  rc audit --limit 50
  rc audit --start-date 2026-01-01 --end-date 2026-01-31 --json
  rc audit --actor user --actor api_key --action project_updated --json
  rc audit --cursor log_abc --limit 100`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			from, err := parseDateFlag(cmd, "start-date")
			if err != nil {
				return err
			}
			to, err := parseDateFlag(cmd, "end-date")
			if err != nil {
				return err
			}
			if from != nil && to != nil && from.After(to.Time) {
				return usageError{fmt.Errorf("--end-date must be on or after --start-date")}
			}
			for _, actor := range actors {
				if !api.AuditLogActorType(actor).Valid() {
					return usageError{fmt.Errorf("invalid --actor %q: use an actor type from --help", actor)}
				}
			}
			for _, action := range actions {
				if strings.TrimSpace(action) == "" {
					return usageError{fmt.Errorf("--action requires an action type")}
				}
			}
			rt := RuntimeFrom(cmd.Context())
			projectID, err := requireProject(rt)
			if err != nil {
				return err
			}
			client, err := rt.API()
			if err != nil {
				return err
			}
			page, err := listAuditEntries(cmd.Context(), client.Audit, projectID, opts, api.ListAuditLogsParams{StartDate: from, EndDate: to}, actors, actions)
			if err != nil {
				return err
			}
			rows := make([][]string, 0, len(page.Items))
			for _, log := range page.Items {
				rows = append(rows, []string{
					formatMillis(log.OccurredAt),
					log.ActionType,
					log.ActorIdentifier,
					log.TargetType,
					log.TargetIdentifier,
				})
			}
			return renderList(rt, page, output.Table{
				Columns: []string{"OCCURRED", "ACTION", "ACTOR", "TARGET TYPE", "TARGET"},
				Rows:    rows,
			})
		},
	}
	addListFlags(cmd, &opts)
	cmd.Flags().String("start-date", "", "first day to include (YYYY-MM-DD)")
	cmd.Flags().String("end-date", "", "last day to include (YYYY-MM-DD)")
	cmd.Flags().StringArrayVar(&actors, "actor", nil, "actor type: user, api_key, developer_api_key, service_account, oauth_client, system (repeatable)")
	cmd.Flags().StringArrayVar(&actions, "action", nil, "exact action type, e.g. project_updated (repeatable)")
	return cmd
}

func listAuditEntries(ctx context.Context, service *api.AuditService, project string, opts api.ListOptions, dates api.ListAuditLogsParams, actors, actions []string) (*api.Page[api.AuditLog], error) {
	if len(actors) == 0 && len(actions) == 0 {
		return service.List(ctx, project, opts, dates)
	}
	// API v2 filters by date only. Bound reads even when no entries match.
	matches := make([]api.AuditLog, 0, opts.Limit)
	cursor := opts.StartingAfter
	for scanned := 0; ; scanned += defaultListLimit {
		page, err := service.List(ctx, project, api.ListOptions{Limit: defaultListLimit, StartingAfter: cursor}, dates)
		if err != nil {
			return nil, err
		}
		for i, entry := range page.Items {
			if len(actors) > 0 && !slices.Contains(actors, string(entry.ActorType)) {
				continue
			}
			if len(actions) > 0 && !slices.Contains(actions, entry.ActionType) {
				continue
			}
			matches = append(matches, entry)
			if len(matches) == opts.Limit {
				if i+1 < len(page.Items) {
					// The server cursor would skip the unconsumed part of this page.
					page.NextPage, err = auditResumeURL(page.URL, entry.ID, dates)
					if err != nil {
						return nil, err
					}
				}
				break
			}
		}
		next := page.NextCursor()
		if next != "" && next == cursor {
			return nil, fmt.Errorf("audit pagination did not advance")
		}
		cursor = next
		if len(matches) == opts.Limit || cursor == "" || scanned+defaultListLimit >= api.MaxListLimit {
			page.Items = matches
			return page, nil
		}
	}
}

func auditResumeURL(base, after string, dates api.ListAuditLogsParams) (string, error) {
	u, err := url.Parse(base)
	if err != nil {
		return "", err
	}
	q := u.Query()
	q.Set("starting_after", after)
	if dates.StartDate != nil {
		q.Set("start_date", dates.StartDate.String())
	}
	if dates.EndDate != nil {
		q.Set("end_date", dates.EndDate.String())
	}
	u.RawQuery = q.Encode()
	return u.String(), nil
}
