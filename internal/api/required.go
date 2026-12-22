package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
)

var jsonUnmarshaler = reflect.TypeFor[json.Unmarshaler]()

// CheckRequiredKeys reports required keys that are missing from a raw JSON
// body, and nulls where the API takes none, using the generated request type v
// as the source of truth.
//
// make gen leaves omitempty off exactly the fields the spec lists as required,
// so a field without omitempty is required. Run this on the raw input before
// decoding: once decoded, a missing key and an empty value look the same, and
// json.Marshal sends "" / {} / null for it. A null has the same problem unless
// its type is a pointer, which is how make gen marks a nullable value.
func CheckRequiredKeys(data []byte, v any) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var raw any
	if err := dec.Decode(&raw); err != nil {
		return fmt.Errorf("invalid config JSON: %w", err)
	}
	var problems []string
	walkRequired("", raw, reflect.TypeOf(v), &problems)
	if len(problems) == 0 {
		return nil
	}
	slices.Sort(problems)
	return fmt.Errorf("invalid config:\n  %s", strings.Join(problems, "\n  "))
}

func walkRequired(path string, raw any, t reflect.Type, problems *[]string) {
	if raw == nil {
		if t.Kind() != reflect.Pointer && t.Kind() != reflect.Interface && !decodesItself(t) {
			*problems = append(*problems, nullProblem(path, t))
		}
		return
	}
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if decodesItself(t) {
		return
	}
	switch t.Kind() {
	case reflect.Struct:
		obj, ok := raw.(map[string]any)
		if !ok {
			return // a type mismatch: decoding reports it
		}
		var missing []string
		walkStructFields(path, obj, t, &missing, problems)
		if len(missing) > 0 {
			loc := path
			if loc == "" {
				loc = "/"
			}
			*problems = append(*problems, fmt.Sprintf("%s: missing %s", loc, quoteList(missing)))
		}
	case reflect.Slice, reflect.Array:
		if arr, ok := raw.([]any); ok {
			for i, item := range arr {
				walkRequired(fmt.Sprintf("%s/%d", path, i), item, t.Elem(), problems)
			}
		}
	case reflect.Map:
		if obj, ok := raw.(map[string]any); ok {
			for k, item := range obj {
				walkRequired(path+"/"+k, item, t.Elem(), problems)
			}
		}
	}
}

// decodesItself reports whether t's tags can't be trusted to describe its JSON,
// as with unions. A struct that also accepts additional properties has a
// generated decoder too, but its tags still mark the required fields.
func decodesItself(t reflect.Type) bool {
	if !reflect.PointerTo(t).Implements(jsonUnmarshaler) {
		return false
	}
	if t.Kind() == reflect.Struct {
		if _, ok := t.FieldByName("AdditionalProperties"); ok {
			return false
		}
	}
	return true
}

func walkStructFields(path string, obj map[string]any, t reflect.Type, missing, problems *[]string) {
	for i := range t.NumField() {
		f := t.Field(i)
		tag := f.Tag.Get("json")
		name, opts, _ := strings.Cut(tag, ",")
		if f.Anonymous && name == "" {
			ft := f.Type
			if ft.Kind() == reflect.Pointer {
				ft = ft.Elem()
			}
			if ft.Kind() == reflect.Struct {
				walkStructFields(path, obj, ft, missing, problems)
			}
			continue
		}
		if !f.IsExported() || name == "-" {
			continue
		}
		if name == "" {
			name = f.Name
		}
		val, present := obj[name]
		required := !slices.Contains(strings.Split(opts, ","), "omitempty")
		if !present {
			if required {
				*missing = append(*missing, name)
			}
			continue
		}
		if val == nil && !required {
			continue // decodes to an omitted field, so nothing is overwritten
		}
		walkRequired(path+"/"+name, val, f.Type, problems)
	}
}

func nullProblem(path string, t reflect.Type) string {
	if path == "" {
		path = "/"
	}
	problem := path + ": can't be null"
	switch {
	case t == reflect.TypeFor[string]():
		problem += `; use "" for an empty value`
	case t.Kind() == reflect.Slice:
		problem += "; use [] for an empty list"
	}
	return problem
}

func quoteList(keys []string) string {
	slices.Sort(keys)
	q := make([]string, len(keys))
	for i, k := range keys {
		q[i] = "'" + k + "'"
	}
	if len(q) == 1 {
		return "property " + q[0]
	}
	return "properties " + strings.Join(q, ", ")
}
