package cli

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/charmbracelet/huh"
	"github.com/spf13/cobra"

	"github.com/revenuecat/cli/internal/api"
	"github.com/revenuecat/cli/internal/output"
	"github.com/revenuecat/cli/internal/tui"
)

func newCheckpointsCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "checkpoints",
		Aliases: []string{"checkpoint"},
		// Hidden from --help until Checkpoint rules roll out.
		Annotations: map[string]string{annotationSurface: surfaceExperimental},
		Short:       "Manage Checkpoints",
		Long: `A Checkpoint is a point in your app, such as app open or after onboarding,
where Checkpoint rules decide which Flow a customer sees.`,
		Example: `  rc checkpoints list
  rc checkpoints create --identifier after_onboarding`,
	}
	cmd.AddCommand(newCheckpointsListCmd(), newCheckpointsCreateCmd(), newCheckpointsReorderCmd())
	return cmd
}

func newCheckpointsListCmd() *cobra.Command {
	cmd := fromAPI(ListCheckpointsBinding)
	cmd.Command.Short = "List Checkpoints"
	cmd.Command.Long = `Lists the project's Checkpoints with the identifier your app uses for each one.`
	cmd.Command.Example = `  rc checkpoints list
  rc checkpoints list --json | jq '.data.items[] | {id, identifier}'`
	cmd.SetRows([]string{"ID", "IDENTIFIER", "CREATED VIA", "CREATED"}, func(c api.Checkpoint) []string {
		return []string{c.ID, c.Identifier, nonEmpty(string(c.CreatedVia), "—"), formatMillis(c.CreatedAt)}
	})
	return cmd.Command
}

func newCheckpointsCreateCmd() *cobra.Command {
	var identifier string
	cmd := &cobra.Command{
		Annotations: withOperations(nil, "create-checkpoint"),
		Use:         "create",
		Short:       "Create a Checkpoint",
		Long: `Registers the identifier your app will use before the SDK encounters it.
Use letters, digits, underscores or hyphens; the API saves it in lower case.
Requires Checkpoint access for the project. Creating a Checkpoint does not
attach or activate a Flow; use targeting rules to choose what it shows.

Confirmation: no prompt — nothing changes for customers.`,
		Example: `  rc checkpoints create --identifier after_onboarding
  rc checkpoints create --identifier after_onboarding --json --no-input`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			rt := RuntimeFrom(cmd.Context())
			projectID, err := requireProject(rt)
			if err != nil {
				return err
			}
			if strings.TrimSpace(identifier) == "" {
				if err := tui.Form(!rt.CanPrompt()).
					Field(huh.NewInput().Title("Identifier").Value(&identifier).Validate(func(s string) error {
						return tui.Required("--identifier")(strings.TrimSpace(s))
					})).
					Run(); err != nil {
					return err
				}
			}
			client, err := rt.API()
			if err != nil {
				return err
			}
			checkpoint, err := client.Checkpoints.Create(cmd.Context(), projectID, api.CreateCheckpointRequest{Identifier: identifier})
			if err != nil {
				return err
			}
			rt.Out.Success("Created checkpoint " + checkpoint.ID)
			return rt.Out.Render(checkpoint)
		},
	}
	cmd.Flags().StringVar(&identifier, "identifier", "", "identifier your app uses for the Checkpoint, up to 255 characters (required)")
	return cmd
}

func newCheckpointsReorderCmd() *cobra.Command {
	var ruleIDs []string
	cmd := &cobra.Command{
		Annotations: withOperations(requiresConfirmation(), "reorder-checkpoint-rules"),
		Use:         "reorder [checkpoint-id]",
		Short:       "Reorder the targeting rules within a Checkpoint",
		Long: `Sets the order in which a Checkpoint's targeting rules are evaluated. The first
matching rule decides which Flow a customer sees. --rule-ids must list every
rule assigned to the Checkpoint exactly once, including inactive rules. Omit
the ID in a terminal to pick from a list; prompts for the order when
--rule-ids is missing.

Confirmation: shows the current and new order, then prompts under TTY; pass
--yes to skip. Required under --no-input.`,
		Example: `  rc checkpoints reorder chkpt123 --rule-ids chkptrule2,chkptrule1
  rc checkpoints reorder chkpt123 --rule-ids chkptrule2,chkptrule1 --yes --json --no-input`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			rt := RuntimeFrom(cmd.Context())
			newOrder := cleanRuleIDs(ruleIDs)
			if len(newOrder) == 0 && !rt.CanPrompt() {
				return errors.New("pass --rule-ids with every rule ID in evaluation order")
			}
			projectID, err := requireProject(rt)
			if err != nil {
				return err
			}
			client, err := rt.API()
			if err != nil {
				return err
			}
			checkpointID, err := requireID(rt, argAt(args, 0), "checkpoint", func() ([]PickerItem, error) {
				return checkpointPickerItems(cmd.Context(), client, projectID)
			})
			if err != nil {
				return err
			}
			current, err := checkpointRules(cmd.Context(), client, projectID, checkpointID)
			if err != nil {
				return err
			}
			if len(current) == 0 {
				// The API returns an empty list for an unknown Checkpoint too.
				return WithHint(
					fmt.Errorf("no targeting rules are assigned to checkpoint %s", checkpointID),
					"Check the ID with: rc checkpoints list",
				)
			}

			rt.Out.Title("Checkpoint — " + nonEmpty(current[0].checkpointIdentifier, checkpointID))
			rt.Out.Lead("The first matching rule decides which Flow a customer sees.")
			showRuleOrder(rt, "Current", current)
			if len(newOrder) == 0 {
				if newOrder, err = promptRuleOrder(current); err != nil {
					return err
				}
			}
			reordered, err := arrangeRules(checkpointID, current, newOrder)
			if err != nil {
				return err
			}
			showRuleOrder(rt, "New", reordered)
			if err := confirmOrAbort(rt, "Reorder checkpoint rules now?"); err != nil {
				return err
			}
			order, err := client.Checkpoints.ReorderRules(cmd.Context(), projectID, checkpointID, newOrder)
			if err != nil {
				return err
			}
			rt.Out.Success("Reordered rules for checkpoint " + order.CheckpointID)
			return rt.Out.Render(order)
		},
	}
	cmd.Flags().StringSliceVar(&ruleIDs, "rule-ids", nil, "every rule ID assigned to the Checkpoint, comma-separated in evaluation order (required)")
	return cmd
}

type checkpointRule struct {
	id, name, state      string
	position             int
	checkpointIdentifier string
}

// checkpointRules returns the Checkpoint's rules in evaluation order. The API
// lists them grouped by state, so the order has to come from position.
func checkpointRules(ctx context.Context, client *api.Client, projectID, checkpointID string) ([]checkpointRule, error) {
	page, err := client.TargetingRules.List(ctx, projectID, api.ListTargetingRulesOptions{
		ListOptions:  api.ListOptions{All: true},
		CheckpointID: checkpointID,
		Expand:       []string{"items.checkpoint"},
	})
	if err != nil {
		return nil, err
	}
	var rules []checkpointRule
	for _, rule := range page.Items {
		data, err := json.Marshal(rule.Checkpoints)
		if err != nil {
			return nil, err
		}
		var assignments []api.TargetingRuleCheckpointsItem
		if err := json.Unmarshal(data, &assignments); err != nil {
			return nil, fmt.Errorf("reading checkpoints of rule %s: %w", rule.ID, err)
		}
		for _, a := range assignments {
			if a.CheckpointID != checkpointID {
				continue
			}
			r := checkpointRule{id: rule.ID, name: rule.DisplayName, state: rule.State, position: a.Position}
			if a.Checkpoint != nil {
				r.checkpointIdentifier = a.Checkpoint.Identifier
			}
			rules = append(rules, r)
		}
	}
	slices.SortStableFunc(rules, func(a, b checkpointRule) int { return cmp.Compare(a.position, b.position) })
	return rules, nil
}

// arrangeRules returns current in the requested order, or an error naming
// every ID that stops ruleIDs from being a complete order.
func arrangeRules(checkpointID string, current []checkpointRule, ruleIDs []string) ([]checkpointRule, error) {
	remaining := make(map[string]checkpointRule, len(current))
	for _, rule := range current {
		remaining[rule.id] = rule
	}
	var arranged []checkpointRule
	var missing, unexpected, repeated []string
	for i, id := range ruleIDs {
		rule, ok := remaining[id]
		switch {
		case ok:
			arranged = append(arranged, rule)
			delete(remaining, id)
		case slices.Contains(ruleIDs[:i], id):
			repeated = append(repeated, id)
		default:
			unexpected = append(unexpected, id)
		}
	}
	for _, rule := range current {
		if _, ok := remaining[rule.id]; ok {
			missing = append(missing, rule.id)
		}
	}
	var problems []string
	addProblem := func(label string, ids []string) {
		if len(ids) > 0 {
			problems = append(problems, label+": "+strings.Join(ids, ", "))
		}
	}
	addProblem("missing", missing)
	addProblem("not assigned", unexpected)
	addProblem("repeated", repeated)
	if len(problems) > 0 {
		return nil, WithHint(
			fmt.Errorf("the new order must list every rule assigned to checkpoint %s exactly once (%s)", checkpointID, strings.Join(problems, "; ")),
			"Current order: "+joinRuleIDs(current),
		)
	}
	return arranged, nil
}

func promptRuleOrder(current []checkpointRule) ([]string, error) {
	value := joinRuleIDs(current)
	err := tui.Form(false).
		Field(huh.NewInput().Title("New order (comma-separated rule IDs)").Value(&value).Validate(tui.Required("rule order"))).
		Run()
	return cleanRuleIDs(strings.Split(value, ",")), err
}

func showRuleOrder(rt *Runtime, label string, rules []checkpointRule) {
	for i, rule := range rules {
		rt.Out.Field(fmt.Sprintf("%s %d", label, i+1), rule.id, fmt.Sprintf("%s (%s)", rule.name, rule.state))
	}
	rt.Out.Blank()
}

func joinRuleIDs(rules []checkpointRule) string {
	ids := make([]string, len(rules))
	for i, rule := range rules {
		ids[i] = rule.id
	}
	return output.SanitizeLine(strings.Join(ids, ","))
}

func cleanRuleIDs(ids []string) []string {
	var cleaned []string
	for _, id := range ids {
		if id = strings.TrimSpace(id); id != "" {
			cleaned = append(cleaned, id)
		}
	}
	return cleaned
}

func checkpointPickerItems(ctx context.Context, client *api.Client, projectID string) ([]PickerItem, error) {
	page, err := pickerPage(client.Checkpoints.List(ctx, projectID, pickerListOptions))
	if err != nil {
		return nil, err
	}
	items := make([]PickerItem, len(page.Items))
	for i, c := range page.Items {
		items[i] = PickerItem{ID: c.ID, Label: c.Identifier}
	}
	return items, nil
}
