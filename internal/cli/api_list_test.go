package cli

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

func TestBindingGuards(t *testing.T) {
	write := actionBinding[struct{}, struct{}]{binding: binding{Method: "POST"}}
	for message, build := range map[string]func(){
		"missing delete confirmation":       func() { apiCommand("delete", DeleteProductBinding, operationPolicy{unconfirmedWrite: true}) },
		"write must declare consent policy": func() { apiCommand("create", write, operationPolicy{}) },
		"apiRead requires a GET":            func() { apiRead("create", write) },
	} {
		t.Run(message, func(t *testing.T) {
			defer func() {
				if got := recover(); !strings.Contains(fmt.Sprint(got), message) {
					t.Fatalf("panic = %v", got)
				}
			}()
			build()
		})
	}
}

// Lock the user-visible flag contract even when a change arrives via a spec sync.
func TestBoundCommandFlags(t *testing.T) {
	var got strings.Builder
	var visit func(*cobra.Command)
	visit = func(c *cobra.Command) {
		if c.Annotations[operationAnnotation] != "" || c.Annotations[workflowAnnotation] != "" {
			fmt.Fprintf(&got, "%s %s\n", c.Parent().CommandPath(), c.Use)
			c.LocalNonPersistentFlags().VisitAll(func(f *pflag.Flag) {
				if c.Root().PersistentFlags().Lookup(f.Name) != nil || f.Name == "help" {
					t.Errorf("%s shadows --%s", c.CommandPath(), f.Name)
				}
				fmt.Fprintf(&got, "  --%s %s default=%q required=%t %s\n", f.Name, f.Value.Type(), f.DefValue, len(f.Annotations[cobra.BashCompOneRequiredFlag]) > 0, f.Usage)
			})
		}
		for _, child := range c.Commands() {
			visit(child)
		}
	}
	visit(NewRootCmd("test"))
	const path = "testdata/api_flags.golden"
	if os.Getenv("UPDATE_SNAPSHOTS") == "1" {
		if err := os.WriteFile(path, []byte(got.String()), 0644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(want) != got.String() {
		t.Fatalf("bound flags changed. Review with UPDATE_SNAPSHOTS=1 go test ./internal/cli -run TestBoundCommandFlags\n%s", got.String())
	}
}
func TestDefaultListBinding(t *testing.T) {
	a, b := fromAPI(ListCustomerAliasesBinding), fromAPI(ListCustomerAliasesBinding)
	if a.Command.Use != "list <customer-id>" || a.Command.Args(a.Command, nil) == nil || a.Command.Short == "" {
		t.Fatal(a.Command.Use, a.Command.Short)
	}
	if err := a.Command.Flags().Set("limit", "5"); err != nil {
		t.Fatal(err)
	}
	if b.Command.Flags().Lookup("limit").Changed {
		t.Fatal("list flag state leaked between instances")
	}
}
