package cli

import "github.com/revenuecat/cli/internal/api"

type operationTarget struct {
	*Runtime
	client      *api.Client
	project, id string
}

type inputField struct {
	Name, Kind, Help string
	Required         bool
	Choices          []string
}

type binding struct {
	ID, Method, Summary string
	Args                []string
	Fields              []inputField
}

type actionBinding[P, T any] struct {
	binding
	Call func(operationTarget, []string, P) (*T, error)
}

type listBinding[T, P any] struct {
	binding
	Fetch func(operationTarget, api.ListOptions, P) (*api.Page[T], error)
}
