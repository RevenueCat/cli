package apispec

import (
	"encoding/json"
	"testing"
)

func TestCatalog(t *testing.T) {
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Operations) == 0 || len(c.Components.Schemas) == 0 {
		t.Fatal("empty API catalog")
	}
	bodies, examples := 0, 0
	for id, raw := range c.Operations {
		var op Operation
		if err := json.Unmarshal(raw, &op); err != nil {
			t.Errorf("%s: %v", id, err)
			continue
		}
		if op.ID != id || op.Method == "" || op.Path == "" {
			t.Errorf("missing route for %s", id)
		}
		check := func(body Body) {
			name := body.Content["application/json"].Schema.Model()
			if name != "" && c.Components.Schemas[name] == nil {
				t.Errorf("%s references missing model %s", id, name)
			}
		}
		check(op.RequestBody)
		for _, response := range op.Responses {
			check(response)
		}
		if len(op.RequestBody.Content) > 0 {
			bodies++
			if example := c.Example(op, ""); example != nil {
				examples++
				if !json.Valid(example) {
					t.Errorf("%s has an invalid example", id)
				}
			}
		}
	}
	t.Logf("%d operations, %d models, %d of %d request bodies have examples", len(c.Operations), len(c.Components.Schemas), examples, bodies)
}

func TestIncompleteExamples(t *testing.T) {
	c := Catalog{}
	for _, raw := range []string{
		`{"required":["name","rules"],"properties":{"name":{"example":"Sample"}}}`,
		`{"oneOf":[{"example":"first"},{"example":"second"}]}`,
		`{"$ref":"#/components/schemas/Recursive"}`,
	} {
		c.Components.Schemas = map[string]json.RawMessage{"Recursive": json.RawMessage(raw)}
		if got := c.example(Schema{Ref: "#/components/schemas/Recursive"}, 0); got != nil {
			t.Errorf("got incomplete example %s", got)
		}
	}
}
