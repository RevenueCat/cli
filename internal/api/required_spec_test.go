package api

import (
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// CheckRequiredKeys trusts make gen to leave omitempty off exactly the fields
// the spec marks required. This pins that down for every request type that
// uses the check, so a generator change can't silently weaken it.
var requiredKeyCheckedTypes = map[string]any{
	"CreateChartSubscriberListExportParams": CreateChartSubscriberListExportParams{},

	"CreateDiscountCodesRequest":         CreateDiscountCodesRequest{},
	"CreateDiscountRequest":              CreateDiscountRequest{},
	"UpdateDiscountOfferRequest":         UpdateDiscountOfferRequest{},
	"UpdateProjectCustomerCenterRequest": UpdateProjectCustomerCenterRequest{},
	"UpdateProjectUIConfigRequest":       UpdateProjectUIConfigRequest{},
	"CreateVirtualCurrencyRequest":       CreateVirtualCurrencyRequest{},
	"UpdateVirtualCurrencyRequest":       UpdateVirtualCurrencyRequest{},
}

func TestRequiredTagsMatchSpec(t *testing.T) {
	data, err := os.ReadFile("../../docs/specs/openapi-cli.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var spec struct {
		Components struct {
			Schemas map[string]map[string]any `yaml:"schemas"`
		} `yaml:"components"`
	}
	if err := yaml.Unmarshal(data, &spec); err != nil {
		t.Fatal(err)
	}
	schemas := spec.Components.Schemas
	for name, v := range requiredKeyCheckedTypes {
		compareRequired(t, name, schemas, schemas[name], reflect.TypeOf(v), map[string]bool{})
	}
}

func compareRequired(t *testing.T, path string, schemas map[string]map[string]any, schema map[string]any, typ reflect.Type, seen map[string]bool) {
	t.Helper()
	for typ.Kind() == reflect.Pointer || typ.Kind() == reflect.Slice || typ.Kind() == reflect.Map {
		typ = typ.Elem()
	}
	schema = resolve(schemas, schema, seen)
	if schema == nil || typ.Kind() != reflect.Struct || decodesItself(typ) {
		return
	}
	if items, ok := schema["items"].(map[string]any); ok {
		compareRequired(t, path+"[]", schemas, items, typ, seen)
		return
	}
	if ap, ok := schema["additionalProperties"].(map[string]any); ok && schema["properties"] == nil {
		compareRequired(t, path+"{}", schemas, ap, typ, seen)
		return
	}
	props, _ := schema["properties"].(map[string]any)
	var required []string
	if r, ok := schema["required"].([]any); ok {
		for _, k := range r {
			required = append(required, k.(string))
		}
	}
	for i := range typ.NumField() {
		f := typ.Field(i)
		name, opts, _ := strings.Cut(f.Tag.Get("json"), ",")
		if name == "" || name == "-" {
			continue
		}
		tagRequired := !slices.Contains(strings.Split(opts, ","), "omitempty")
		if specRequired := slices.Contains(required, name); tagRequired != specRequired {
			t.Errorf("%s.%s: spec required=%v, but omitempty says required=%v", path, name, specRequired, tagRequired)
		}
		if p, ok := props[name].(map[string]any); ok {
			compareRequired(t, path+"."+name, schemas, p, f.Type, seen)
		}
	}
}

// resolve follows a $ref (once per schema, to stop on recursive schemas),
// including a nullable one: anyOf/oneOf of a single $ref and type null.
func resolve(schemas map[string]map[string]any, schema map[string]any, seen map[string]bool) map[string]any {
	for _, key := range []string{"anyOf", "oneOf"} {
		variants, ok := schema[key].([]any)
		if !ok {
			continue
		}
		var refs []map[string]any
		for _, v := range variants {
			if m, ok := v.(map[string]any); ok && m["type"] != "null" {
				refs = append(refs, m)
			}
		}
		if len(refs) != 1 {
			return nil // a real union: its generated type decodes itself
		}
		schema = refs[0]
	}
	ref, ok := schema["$ref"].(string)
	if !ok {
		return schema
	}
	name := strings.TrimPrefix(ref, "#/components/schemas/")
	if seen[name] {
		return nil
	}
	seen[name] = true
	return schemas[name]
}
