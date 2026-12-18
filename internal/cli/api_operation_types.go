package cli

import (
	"github.com/spf13/cobra"

	"github.com/revenuecat/cli/internal/api"
)

type operationTarget struct {
	*Runtime
	client      *api.Client
	project, id string
}

// Each command gets its own flag storage. Read it only after Cobra has parsed arguments.
type inputFlags[P any] func(*cobra.Command) func() (P, error)

func (f inputFlags[P]) bind(cmd *cobra.Command) func() (P, error) {
	if f == nil {
		return func() (P, error) { var zero P; return zero, nil }
	}
	return f(cmd)
}

type binding struct {
	ID, Method, Summary string
	Args                []string
}

type actionBinding[P, T any] struct {
	binding
	UUIDArgs []int
	Flags    inputFlags[P]
	Call     func(operationTarget, []string, P) (*T, error)
}

type listBinding[T, P any] struct {
	binding
	Flags inputFlags[P]
	Fetch func(operationTarget, api.ListOptions, P) (*api.Page[T], error)
}
