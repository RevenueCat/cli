package api

import (
	"context"
	"encoding/json"
)

// InputField describes a flat request property or query parameter.
type InputField struct {
	Name, Kind, Help string
	Required         bool
	Choices          []string
}

// Operation preserves the generated request and response types for each call.
type Operation[P, T any] struct {
	ID, Summary, Method string
	Account             bool
	Args                []string
	Fields              []InputField
	Call                func(context.Context, *Client, string, []string, P) (*T, error)
}

// SearchResults retains a single response for JSON output. Re-encoding the
// typed page would discard explicit nulls in both the page and its items.
type SearchResults[T any] struct {
	Page[T]
	raw json.RawMessage
}

func (s *SearchResults[T]) UnmarshalJSON(data []byte) error {
	if err := json.Unmarshal(data, &s.Page); err != nil {
		return err
	}
	return s.raw.UnmarshalJSON(data)
}

func (s SearchResults[T]) MarshalJSON() ([]byte, error) {
	if s.raw == nil {
		return json.Marshal(s.Page)
	}
	return s.raw.MarshalJSON()
}
