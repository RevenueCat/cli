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

func (f inputFlags[P]) bind(cmd *cobra.Command, validate func(P) error) func() (P, error) {
	read := func() (P, error) { var zero P; return zero, nil }
	if f != nil {
		read = f(cmd)
	}
	if validate == nil {
		return read
	}
	return func() (P, error) {
		input, err := read()
		if err != nil {
			return input, err
		}
		return input, validate(input)
	}
}

type binding struct {
	ID, Method, Summary string
	Args                []string
}

type actionBinding[P, T any] struct {
	binding
	UUIDArgs []int
	Flags    inputFlags[P]
	Validate func(P) error
	Call     func(operationTarget, []string, P) (*T, error)
}

type listBinding[T, P any] struct {
	binding
	Flags    inputFlags[P]
	Validate func(P) error
	Fetch    func(operationTarget, api.ListOptions, P) (*api.Page[T], error)
}
