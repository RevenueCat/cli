package cli

import (
	"strings"

	"github.com/spf13/cobra"

	"github.com/revenuecat/cli/internal/api"
	"github.com/revenuecat/cli/internal/output"
)

func newExperimentsIterationsCmd() *cobra.Command {
	cmd := fromAPI(ListExperimentIterationsBinding).WithPicker("iterations [id]", func(c *cobra.Command, rt *Runtime, client *api.Client, project, id string) (string, error) {
		return requireID(rt, id, "experiment", func() ([]PickerItem, error) { return experimentPickerItems(c, client, project) })
	})
	cmd.Command.Short = "List an experiment's iterations"
	cmd.Command.Long = "Lists an experiment's iterations, newest first, with the changes from the previous iteration. A new iteration starts when a variant is added or removed, or when the audience changes. Each iteration has its own results. Pass an iteration ID to show or results with --iteration. An experiment without iterations has an empty list. Use --limit for more than the default and --cursor to continue."
	cmd.Command.Example = "  rc experiments iterations exp123\n  rc experiments iterations exp123 --json"
	cmd.Table = func(items []api.ExperimentIterationSummary) (output.Table, error) {
		rows := make([][]string, 0, len(items))
		for _, iteration := range items {
			rows = append(rows, []string{
				experimentIterationNumberLabel(&iteration.ExperimentIteration),
				iteration.ID,
				formatMillis(int64(iteration.StartedAt)),
				nonEmpty(formatMillisPtr((*int64)(iteration.EndedAt)), "—"),
				experimentIterationChangesLabel(iteration),
			})
		}
		empty := ""
		if cmd.opts.StartingAfter == "" {
			empty = "This experiment has no iterations."
		}
		return output.Table{Columns: []string{"ITERATION", "ID", "STARTED", "ENDED", "CHANGES"}, Rows: rows, Empty: empty}, nil
	}
	cmd.AfterRender = func(t operationTarget, items []api.ExperimentIterationSummary) {
		if len(items) > 0 {
			t.Out.Hint("rc experiments results " + output.SanitizeLine(t.id) + " --iteration <iteration-id>")
		}
	}
	return cmd.Command
}

// experimentIterationChangesLabel returns "unknown" for a later iteration
// without changes: every later iteration starts with a change, so the API
// could not compare its setup with the previous one.
func experimentIterationChangesLabel(iteration api.ExperimentIterationSummary) string {
	if len(iteration.Changes) == 0 {
		if iteration.IterationNumber > 1 {
			return "unknown"
		}
		return "—"
	}
	labels := make([]string, len(iteration.Changes))
	for i, change := range iteration.Changes {
		switch {
		case change.VariantAdded != nil:
			labels[i] = "added " + experimentIterationVariantLabel(change.VariantAdded)
		case change.VariantRemoved != nil:
			labels[i] = "removed " + experimentIterationVariantLabel(change.VariantRemoved)
		case change.AudienceChanged != nil:
			labels[i] = "audience: " + experimentAudienceChangeLabel(change.AudienceChanged)
		default:
			labels[i] = change.Type
		}
	}
	return strings.Join(labels, "; ")
}

func experimentIterationVariantLabel(variant *api.ExperimentIterationVariantChange) string {
	return variant.Key + " (" + experimentOfferingID(variant.Offering) + ")"
}

func experimentAudienceChangeLabel(change *api.ExperimentIterationAudienceChange) string {
	previous, current := pinnedAudienceLabel(change.Previous), pinnedAudienceLabel(change.Current)
	if previous == current {
		return current + " (rules changed)"
	}
	return previous + " → " + current
}

func pinnedAudienceLabel(audience *api.ExperimentPinnedAudience) string {
	if audience == nil {
		return "All eligible customers"
	}
	// Custom rules have no name. A saved audience can have a blank name from
	// before names were required.
	if audience.Name == nil {
		return "custom rules"
	}
	if strings.TrimSpace(*audience.Name) == "" {
		return "unnamed saved audience"
	}
	return *audience.Name
}
