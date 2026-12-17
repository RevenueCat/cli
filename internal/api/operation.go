package api

import "context"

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
