package cli

import (
	"slices"
	"testing"

	"github.com/revenuecat/cli/internal/apispec"
)

func TestAPIBindings(t *testing.T) {
	c, err := apispec.Load()
	if err != nil {
		t.Fatal(err)
	}
	root := NewRootCmd("test")
	bindings := apiBindings(root)
	for id, paths := range bindings {
		if _, ok := c.Operations[id]; !ok {
			t.Errorf("stale client mapping %s: %v", id, paths)
		}
	}
	for id := range coverageNotes {
		if len(bindings[id].labels()) == 0 {
			t.Errorf("stale coverage note %s", id)
		}
	}
	if !slices.Equal(bindings["list-customer-events"].Commands, []string{"rc customers ads", "rc customers events"}) {
		t.Fatal(bindings["list-customer-events"])
	}
}

func TestHandwrittenCommandSharingABinding(t *testing.T) {
	root := NewRootCmd("test")
	cmd := findCommand(t, root, "offerings verify")
	cmd.Annotations = withOperations(cmd.Annotations, "get-offering")
	if cmd.Annotations[operationAnnotation] != "" {
		t.Fatal("handwritten commands must not inherit generated flag or route tests")
	}
	paths := apiBindings(root)["get-offering"].Commands
	if !slices.Equal(paths, []string{"rc offerings show", "rc offerings verify"}) {
		t.Fatal(paths)
	}
}

func TestOperationCoverage(t *testing.T) {
	b := apiBindings(NewRootCmd("test"))
	for id, path := range map[string]string{"update-offering": "rc offerings set-current", "create-experiment": "rc experiments duplicate", "create-entitlement": "rc entitlements create", "update-entitlement": "rc entitlements update"} {
		if !slices.Contains(b[id].Commands, path) {
			t.Errorf("missing %s for %s: %v", path, id, b[id])
		}
	}
	if c := b["list-customer-active-entitlements"]; len(c.Commands) > 0 || !slices.Contains(c.Interactive, "rc customers show") {
		t.Fatal(c)
	}
	if c := b["list-checkpoints"]; len(c.Commands) > 0 || !slices.Contains(c.Experimental, "rc checkpoints list") {
		t.Fatal(c)
	}
}
