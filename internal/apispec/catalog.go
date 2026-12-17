// Package apispec exposes the bundled API v2 contract without making requests.
package apispec

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"sync"
)

//go:embed catalog.json.gz
var compressed []byte

// Load inflates the catalog only when a caller needs it. Treat the result as read-only.
var Load = sync.OnceValues(func() (*Catalog, error) {
	r, err := gzip.NewReader(bytes.NewReader(compressed))
	if err != nil {
		return nil, err
	}
	defer r.Close()
	var catalog Catalog
	if err := json.NewDecoder(r).Decode(&catalog); err != nil {
		return nil, err
	}
	return &catalog, nil
})

type Catalog struct {
	Operations map[string]json.RawMessage
	Components struct {
		Schemas map[string]json.RawMessage
	}
}

type Summary struct {
	ID     string   `json:"operationId"`
	Method string   `json:"method"`
	Path   string   `json:"path"`
	Title  string   `json:"summary"`
	Tags   []string `json:"tags"`
}

type Operation struct {
	Summary
	Scopes     []string `json:"x-scopes"`
	Parameters []struct {
		Name     string
		In       string
		Required bool
		Schema   Schema
	}
	RequestBody Body
	Responses   map[string]Body
}

type Body struct {
	Ref         string `json:"$ref"`
	Description string
	Content     map[string]struct {
		Schema   Schema
		Example  json.RawMessage
		Examples map[string]struct{ Value json.RawMessage }
	}
}

// Schema projects just the fields used by the human view and example builder.
// The original JSON stays available for consumers that need the full contract.
type Schema struct {
	Ref        string `json:"$ref"`
	Type       json.RawMessage
	Format     string
	Enum       []any
	Default    json.RawMessage
	Example    json.RawMessage
	OneOf      []Schema
	AnyOf      []Schema
	AllOf      []Schema
	Properties map[string]Schema
	Required   []string
}

func (s Schema) Model() string { return strings.TrimPrefix(s.Ref, "#/components/schemas/") }

// Variants lists request examples the caller can select explicitly.
func (c *Catalog) Variants(op Operation) []string {
	media := op.RequestBody.Content["application/json"]
	names := map[string]bool{}
	for name, v := range media.Examples {
		if v.Value != nil {
			names[name] = true
		}
	}
	s := media.Schema
	if s.Ref != "" {
		var target Schema
		if json.Unmarshal(c.Components.Schemas[s.Model()], &target) == nil {
			s = target
		}
	}
	for _, choice := range s.OneOf {
		if name := choice.Model(); name != "" && c.example(choice, 0) != nil {
			names[name] = true
		}
	}
	return slices.Sorted(maps.Keys(names))
}

// Example uses published values only. Never invent a value for a missing
// required field or silently select a branch of a union.
func (c *Catalog) Example(op Operation, variant string) json.RawMessage {
	media := op.RequestBody.Content["application/json"]
	if variant != "" {
		if v, ok := media.Examples[variant]; ok {
			return v.Value
		}
		s := media.Schema
		if s.Ref != "" {
			var target Schema
			if json.Unmarshal(c.Components.Schemas[s.Model()], &target) != nil {
				return nil
			}
			s = target
		}
		for _, choice := range s.OneOf {
			if choice.Model() == variant {
				return c.example(choice, 0)
			}
		}
		return nil
	}
	if media.Example != nil {
		return media.Example
	}
	for _, name := range slices.Sorted(maps.Keys(media.Examples)) {
		if v := media.Examples[name].Value; v != nil {
			return v
		}
	}
	return c.example(media.Schema, 0)
}

func (c *Catalog) example(s Schema, depth int) json.RawMessage {
	if depth > 32 {
		return nil
	}
	if s.Example != nil {
		return s.Example
	}
	if s.Ref != "" {
		var target Schema
		if json.Unmarshal(c.Components.Schemas[s.Model()], &target) != nil {
			return nil
		}
		return c.example(target, depth+1)
	}
	if len(s.OneOf)+len(s.AllOf)+len(s.AnyOf) > 0 {
		return nil
	}
	value := map[string]json.RawMessage{}
	for _, k := range s.Required {
		field := c.example(s.Properties[k], depth+1)
		if field == nil {
			return nil
		}
		value[k] = field
	}
	if len(s.Required) == 0 {
		for name, property := range s.Properties {
			if field := c.example(property, depth+1); field != nil {
				value[name] = field
			}
		}
		if len(value) == 0 {
			return nil
		}
	}
	raw, _ := json.Marshal(value)
	return raw
}
