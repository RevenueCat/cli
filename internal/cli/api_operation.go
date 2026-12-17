package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/revenuecat/cli/internal/api"
	"github.com/revenuecat/cli/internal/output"
	"github.com/revenuecat/cli/internal/tui"
)

func flagName(name string) string { return strings.ReplaceAll(name, "_", "-") }

func addInputFlags(cmd *cobra.Command, fields []api.InputField) {
	for _, f := range fields {
		name := flagName(f.Name)
		help := strings.ReplaceAll(f.Help, "`", "")
		if len(f.Choices) > 0 {
			help += " (" + strings.Join(f.Choices, ", ") + ")"
		}
		switch f.Kind {
		case "boolean":
			cmd.Flags().Bool(name, false, help)
		case "integer":
			cmd.Flags().Int(name, 0, help)
		case "strings":
			cmd.Flags().StringArray(name, nil, help)
		default:
			cmd.Flags().String(name, "", help)
		}
		if f.Required {
			_ = cmd.MarkFlagRequired(name)
		}
	}
}

// Only supplied flags go on the wire. In particular, false and omission
// must remain distinct for optional boolean query and request fields.
func readInput[P any](cmd *cobra.Command, fields []api.InputField, requiredMessage string) (P, error) {
	var input P
	if len(fields) == 0 {
		return input, nil
	}
	var blank string
	values := map[string]any{}
	flags := cmd.Flags()
	for _, f := range fields {
		name := flagName(f.Name)
		if !flags.Changed(name) {
			continue
		}
		var choices []string
		switch f.Kind {
		case "integer":
			values[f.Name], _ = flags.GetInt(name)
		case "boolean":
			values[f.Name], _ = flags.GetBool(name)
		case "strings":
			choices, _ = flags.GetStringArray(name)
			values[f.Name] = choices
		default:
			v, _ := flags.GetString(name)
			if f.Kind == "date" {
				if _, err := time.Parse(time.DateOnly, v); err != nil {
					return input, usageError{fmt.Errorf("--%s must be YYYY-MM-DD", name)}
				}
			}
			if f.Required && strings.TrimSpace(v) == "" {
				blank = name
			}
			choices = []string{v}
			values[f.Name] = v
		}
		for _, v := range choices {
			if len(f.Choices) > 0 && !slices.Contains(f.Choices, v) {
				return input, usageError{fmt.Errorf("--%s must be one of %s", name, strings.Join(f.Choices, ", "))}
			}
		}
	}
	if start, ok := values["start_date"].(string); ok {
		if end, ok := values["end_date"].(string); ok && start > end {
			return input, usageError{fmt.Errorf("--end-date must be on or after --start-date")}
		}
	}
	if blank != "" {
		if requiredMessage == "" {
			requiredMessage = fmt.Sprintf("--%s cannot be blank", blank)
		}
		return input, usageError{errors.New(requiredMessage)}
	}
	data, err := json.Marshal(values)
	if err != nil {
		return input, err
	}
	if err := json.Unmarshal(data, &input); err != nil {
		return input, usageError{err}
	}
	return input, nil
}

type idResolver func(*cobra.Command, *Runtime, *api.Client, string, string) (string, error)
type pickerItems func(context.Context, *api.Client, string) ([]PickerItem, error)

func resourcePicker(noun string, items pickerItems) idResolver {
	return func(cmd *cobra.Command, rt *Runtime, client *api.Client, project, id string) (string, error) {
		return requireID(rt, id, noun, func() ([]PickerItem, error) { return items(cmd.Context(), client, project) })
	}
}

type operationTarget struct {
	*Runtime
	client      *api.Client
	project, id string
}

type apiAction[P, T any] struct {
	*cobra.Command
	resolveID idResolver
	argCount  int
	Prepare   func(*Runtime, *P) error
	Render    func(operationTarget, *T) error
}

type operationPolicy struct {
	unconfirmedWrite bool
	requiredMessage  string
	manualRequired   []string // fields validated by a form or by the command itself
	confirm          func(operationTarget) string
	success          func(string) string
}

func apiRead[P, T any](verb string, op api.Operation[P, T]) *cobra.Command {
	if op.Method != "GET" {
		panic("apiRead requires a GET operation: " + op.ID)
	}
	return apiCommand(verb, op, operationPolicy{})
}

// Existing show commands own their expansion policy, including package
// product expansion. Keep that optional API field off their flag surface.
func apiShow[P, T any](op api.Operation[P, T]) *apiAction[P, T] {
	if op.Method != "GET" || len(op.Args) != 1 {
		panic("show requires one resource ID and a GET: " + op.ID)
	}
	op.Fields = slices.DeleteFunc(slices.Clone(op.Fields), func(f api.InputField) bool { return f.Name == "expand" && !f.Required })
	cmd := bindOperation("show", op, operationPolicy{})
	cmd.Use = "show <id>"
	return cmd
}

func (cmd *apiAction[P, T]) Browser(title string, item func(operationTarget, T) tui.BrowserItem) {
	cmd.Render = func(t operationTarget, result *T) error {
		if t.CanPrompt() {
			return tui.RunBrowser(title, []tui.BrowserItem{item(t, *result)})
		}
		return t.Out.Render(result)
	}
}

// apiTable renders a non-paginated read with a custom human view.
func apiTable[P, T any](verb string, op api.Operation[P, T], table func(*T) output.CardTable) *cobra.Command {
	if op.Method != "GET" {
		panic("apiTable requires a GET operation: " + op.ID)
	}
	cmd := bindOperation(verb, op, operationPolicy{})
	cmd.Render = func(rt operationTarget, result *T) error {
		if rt.Out.IsJSON() {
			return rt.Out.Render(result)
		}
		t := table(result)
		return rt.Out.RenderCard(output.Card{Title: op.Summary, Sections: []output.CardSection{{Table: &t, Empty: "no results"}}})
	}
	return cmd.Command
}

func apiCommand[P, T any](verb string, op api.Operation[P, T], policy operationPolicy) *cobra.Command {
	return bindOperation(verb, op, policy).Command
}

func bindOperation[P, T any](verb string, op api.Operation[P, T], policy operationPolicy) *apiAction[P, T] {
	if op.Method == "DELETE" && policy.confirm == nil {
		panic("missing delete confirmation: " + op.ID)
	}
	if op.Method != "GET" && policy.confirm == nil && !policy.unconfirmedWrite {
		panic("write must declare consent policy: " + op.ID)
	}
	cmd := &apiAction[P, T]{
		argCount: len(op.Args),
		Command: &cobra.Command{Use: verb, Short: op.Summary, Args: cobra.ExactArgs(len(op.Args)),
			Annotations: map[string]string{operationAnnotation: op.ID}},
	}
	for _, name := range op.Args {
		cmd.Use += " <" + flagName(name) + ">"
	}
	if policy.confirm != nil {
		cmd.Annotations[annotationRequiresConfirmation] = "true"
	}
	if len(policy.manualRequired) > 0 {
		op.Fields = slices.Clone(op.Fields)
		for i, field := range op.Fields {
			if slices.Contains(policy.manualRequired, field.Name) {
				op.Fields[i].Required = false
			}
		}
	}
	addInputFlags(cmd.Command, op.Fields)
	cmd.RunE = func(c *cobra.Command, args []string) error {
		input, err := readInput[P](c, op.Fields, policy.requiredMessage)
		if err != nil {
			return err
		}
		rt := RuntimeFrom(c.Context())
		var project string
		if !op.Account {
			project, err = requireProject(rt)
			if err != nil {
				return err
			}
		}
		if cmd.Prepare != nil {
			if err := cmd.Prepare(rt, &input); err != nil {
				return err
			}
		}
		client, err := rt.API()
		if err != nil {
			return err
		}
		id := argAt(args, 0)
		if cmd.resolveID != nil {
			id, err = cmd.resolveID(c, rt, client, project, id)
			if err != nil {
				return err
			}
			args = []string{id}
		}
		target := operationTarget{Runtime: rt, client: client, project: project, id: id}
		if policy.confirm != nil {
			if err := confirmOrAbort(rt, policy.confirm(target)); err != nil {
				return err
			}
		}
		result, err := op.Call(c.Context(), client, project, args, input)
		if err != nil {
			return err
		}
		if policy.success != nil {
			rt.Out.Success(policy.success(id))
		}
		if cmd.Render != nil {
			return cmd.Render(target, result)
		}
		return rt.Out.Render(result)
	}
	return cmd
}

// A picker can supply a single resource ID. Keep additional path parameters
// explicit so a binding cannot silently discard one.
func (cmd *apiAction[P, T]) WithPicker(resolve idResolver) *apiAction[P, T] {
	if cmd.argCount != 1 {
		panic("picker requires one resource ID: " + cmd.Use)
	}
	cmd.resolveID = resolve
	cmd.Args = cobra.MaximumNArgs(1)
	cmd.Use = cmd.Name() + " [id]"
	return cmd
}

// catalogDelete retains the historical {ok, id} response and success message.
func catalogDelete(op api.Operation[struct{}, api.DeletedObject], noun string, items pickerItems, question func(operationTarget) string) *cobra.Command {
	if question == nil {
		question = func(t operationTarget) string { return fmt.Sprintf("Delete %s %q?", noun, t.id) }
	}
	cmd := bindOperation("delete", op, operationPolicy{
		confirm: question,
		success: func(id string) string { return "Deleted " + id },
	}).WithPicker(resourcePicker(noun, items))
	cmd.Render = func(t operationTarget, _ *api.DeletedObject) error {
		return t.Out.Render(map[string]any{"ok": true, "id": t.id})
	}
	return cmd.Command
}
