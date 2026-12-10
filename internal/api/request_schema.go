package api

import (
	"bytes"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"golang.org/x/text/language"
	"golang.org/x/text/message"
)

var (
	specOnce sync.Once
	specDoc  any
	specErr  error
)

// ValidateRequestBody checks a raw JSON request body against a request schema
// in the spec embedded by make gen (embedded-spec in oapi-codegen.yaml).
//
// Run it on the raw input before decoding into a generated struct: once a
// config is decoded, a missing required key is indistinguishable from an
// empty one, and json.Marshal sends "" / {} / null for it, which the API then
// accepts and saves.
func ValidateRequestBody(schemaName string, data []byte) error {
	specOnce.Do(func() {
		raw, err := decodeSpecCached()()
		if err != nil {
			specErr = fmt.Errorf("load embedded spec: %w", err)
			return
		}
		specDoc, specErr = jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	})
	if specErr != nil {
		return specErr
	}

	// The spec is OpenAPI 3.1, whose schemas are JSON Schema 2020-12.
	c := jsonschema.NewCompiler()
	c.DefaultDraft(jsonschema.Draft2020)
	if err := c.AddResource("spec.json", specDoc); err != nil {
		return err
	}
	schema, err := c.Compile("spec.json#/components/schemas/" + schemaName)
	if err != nil {
		return fmt.Errorf("request schema %s: %w", schemaName, err)
	}

	inst, err := jsonschema.UnmarshalJSON(bytes.NewReader(data))
	if err != nil {
		return fmt.Errorf("invalid JSON: %w", err)
	}
	var verr *jsonschema.ValidationError
	if err := schema.Validate(inst); !errors.As(err, &verr) {
		return err
	}

	p := message.NewPrinter(language.English)
	var lines []string
	var walk func(*jsonschema.ValidationError)
	walk = func(e *jsonschema.ValidationError) {
		if len(e.Causes) == 0 {
			lines = append(lines, "/"+strings.Join(e.InstanceLocation, "/")+": "+e.ErrorKind.LocalizedString(p))
			return
		}
		for _, c := range e.Causes {
			walk(c)
		}
	}
	walk(verr)
	slices.Sort(lines)
	return fmt.Errorf("invalid config:\n  %s", strings.Join(slices.Compact(lines), "\n  "))
}
