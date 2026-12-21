package cli

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/spf13/cobra"

	"github.com/revenuecat/cli/internal/api"
	"github.com/revenuecat/cli/internal/tui"
)

func flagName(name string) string { return strings.ReplaceAll(name, "_", "-") }

type idResolver func(*cobra.Command, *Runtime, *api.Client, string, string) (string, error)
type pickerItems func(context.Context, *api.Client, string) ([]PickerItem, error)

func resourcePicker(noun string, items pickerItems) idResolver {
	return func(cmd *cobra.Command, rt *Runtime, client *api.Client, project, id string) (string, error) {
		return requireID(rt, id, noun, func() ([]PickerItem, error) { return items(cmd.Context(), client, project) })
	}
}

type apiAction[T any] struct {
	Command   *cobra.Command
	resolveID idResolver
	argCount  int
	Render    func(operationTarget, *T) error
}

type operationPolicy struct {
	unconfirmedWrite bool
	confirm          func(operationTarget) string
	success          func(string) string
}

func apiRead[P, T any](verb string, op actionBinding[P, T]) *cobra.Command {
	if op.Method != "GET" {
		panic("apiRead requires a GET operation: " + op.ID)
	}
	return apiCommand(verb, op, operationPolicy{})
}

func apiShow[P, T any](op actionBinding[P, T]) *apiAction[T] {
	if op.Method != "GET" || len(op.Args) != 1 {
		panic("show requires one resource ID and a GET: " + op.ID)
	}
	cmd := bindOperation("show", op, operationPolicy{})
	cmd.Command.Use = "show <id>"
	return cmd
}

func (cmd *apiAction[T]) Browser(title string, item func(operationTarget, T) tui.BrowserItem) {
	cmd.Render = func(t operationTarget, result *T) error {
		if t.CanPrompt() {
			return tui.RunBrowser(title, []tui.BrowserItem{item(t, *result)})
		}
		return t.Out.Render(result)
	}
}

func apiCommand[P, T any](verb string, op actionBinding[P, T], policy operationPolicy) *cobra.Command {
	return bindOperation(verb, op, policy).Command
}

func bindOperation[P, T any](verb string, op actionBinding[P, T], policy operationPolicy) *apiAction[T] {
	if op.Method == "DELETE" && policy.confirm == nil {
		panic("missing delete confirmation: " + op.ID)
	}
	if op.Method != "GET" && policy.confirm == nil && !policy.unconfirmedWrite {
		panic("write must declare consent policy: " + op.ID)
	}
	cmd := &apiAction[T]{
		argCount: len(op.Args),
		Command: &cobra.Command{Use: verb, Short: op.Summary, Args: cobra.ExactArgs(len(op.Args)),
			Annotations: map[string]string{operationAnnotation: op.ID}},
	}
	if len(op.Args) == 0 {
		cmd.Command.Args = cobra.NoArgs
	}
	if len(op.UUIDArgs) != 0 {
		cmd.Command.Args = cobra.MatchAll(cmd.Command.Args, func(_ *cobra.Command, args []string) error {
			for _, i := range op.UUIDArgs {
				if err := uuid.Validate(args[i]); err != nil {
					return usageError{fmt.Errorf("<%s> must be a valid UUID", flagName(op.Args[i]))}
				}
			}
			return nil
		})
	}
	for _, name := range op.Args {
		cmd.Command.Use += " <" + flagName(name) + ">"
	}
	if policy.confirm != nil {
		cmd.Command.Annotations[annotationRequiresConfirmation] = "true"
	}
	read := op.Flags.bind(cmd.Command, op.Validate)
	cmd.Command.RunE = func(c *cobra.Command, args []string) error {
		input, err := read()
		if err != nil {
			return err
		}
		rt := RuntimeFrom(c.Context())
		project, err := requireProject(rt)
		if err != nil {
			return err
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
		result, err := op.Call(target, args, input)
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
func (cmd *apiAction[T]) WithPicker(resolve idResolver) *apiAction[T] {
	if cmd.argCount != 1 {
		panic("picker requires one resource ID: " + cmd.Command.Use)
	}
	cmd.resolveID = resolve
	cmd.Command.Args = cobra.MaximumNArgs(1)
	cmd.Command.Use = cmd.Command.Name() + " [id]"
	return cmd
}

// catalogDelete retains the historical {ok, id} response and success message.
func catalogDelete(op actionBinding[struct{}, struct{}], noun string, items pickerItems, question func(operationTarget) string) *cobra.Command {
	if question == nil {
		question = func(t operationTarget) string { return fmt.Sprintf("Delete %s %q?", noun, t.id) }
	}
	cmd := bindOperation("delete", op, operationPolicy{
		confirm: question,
		success: func(id string) string { return "Deleted " + id },
	}).WithPicker(resourcePicker(noun, items))
	cmd.Render = func(t operationTarget, _ *struct{}) error {
		return t.Out.Render(map[string]any{"ok": true, "id": t.id})
	}
	return cmd.Command
}
