package cli

import (
	"slices"
	"testing"

	"github.com/revenuecat/cli/internal/api"
	"github.com/revenuecat/cli/internal/apispec"
)

func TestAPIBindings(t *testing.T) {
	c, err := apispec.Load()
	if err != nil {
		t.Fatal(err)
	}
	root := NewRootCmd("test")
	for path := range handwrittenOperations {
		cmd := findCommand(t, root, path)
		if !isDiscoverableRunnable(cmd) {
			t.Errorf("%s is not runnable", path)
		}
		if cmd.Annotations[operationAnnotation] != "" {
			t.Errorf("%s already maps its operation", path)
		}
	}
	bindings := apiBindings(root)
	for id, paths := range bindings {
		if _, ok := c.Operations[id]; !ok {
			t.Errorf("stale client mapping %s: %s", id, paths)
		}
	}
	for id := range coverageNotes {
		if len(bindings[id]) == 0 {
			t.Errorf("stale coverage note %s", id)
		}
	}
	if !slices.Equal(bindings["list-customer-events"], []string{"rc customers ads", "rc customers events"}) {
		t.Fatal(bindings["list-customer-events"])
	}
}

func TestDefaultListBinding(t *testing.T) {
	a, b := fromAPI(api.ListCustomerAliasesOperation), fromAPI(api.ListCustomerAliasesOperation)
	if a.Use != "list <customer-id>" || a.Args(a.Command, nil) == nil || a.Short == "" {
		t.Fatal(a.Use, a.Short)
	}
	if err := a.Flags().Set("limit", "5"); err != nil {
		t.Fatal(err)
	}
	if b.Flags().Lookup("limit").Changed {
		t.Fatal("list flag state leaked between instances")
	}
}
