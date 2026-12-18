package cli

import (
	"fmt"
	"slices"
	"strings"

	"github.com/spf13/cobra"
)

type flagMode uint8

const (
	generatedFlag flagMode = iota + 1
	ignoredFlag
	customFlag
	handwrittenFlag
)

type flagChoice struct {
	mode       flagMode
	name, help string
	register   func(*cobra.Command)
	sources    []string
}

func Default() flagChoice { return flagChoice{mode: generatedFlag} }
func Ignore() flagChoice  { return flagChoice{mode: ignoredFlag} }

func Rename(name string) flagChoice {
	if name == "" || strings.HasPrefix(name, "-") || strings.ContainsAny(name, " =\t\n") {
		panic("invalid CLI flag name: " + name)
	}
	return flagChoice{mode: generatedFlag, name: name}
}

// Custom registers a compatible flag while the command is being constructed.
func Custom(register func(*cobra.Command)) flagChoice {
	if register == nil {
		panic("Custom requires a flag registration function")
	}
	return flagChoice{mode: customFlag, register: register}
}

// Unsupported optional inputs must stay off the CLI until handled in Go.
func (c flagChoice) requireIgnore(field string) {
	if c.mode != ignoredFlag {
		panic("unsupported optional field " + field + ": use Ignore() or a handwritten command")
	}
}

func (c flagChoice) Help(text string) flagChoice {
	if c.mode != generatedFlag {
		panic("Help requires Default or Rename")
	}
	c.help = text
	return c
}

const apiFieldAnnotation = "rc:api-field"

type boundFlag[T any] struct {
	name string
	read func() (*T, error)
}

// Each command owns its storage.
func bindFlag[T any](cmd *cobra.Command, choice flagChoice, field, usage string, required bool,
	register func(string, T, string) *T, get func(string) (T, error)) boundFlag[T] {
	name := flagName(field)
	switch choice.mode {
	case ignoredFlag:
		if required {
			panic("cannot ignore required field " + field)
		}
		return boundFlag[T]{name, func() (*T, error) { return nil, nil }}
	case customFlag:
		choice.register(cmd)
		f := cmd.LocalNonPersistentFlags().Lookup(name)
		if f == nil {
			panic("missing custom flag --" + name)
		}
		if required && !slices.Contains(f.Annotations[cobra.BashCompOneRequiredFlag], "true") {
			panic("custom flag --" + name + " must be marked required")
		}
		if _, err := get(name); err != nil {
			panic(fmt.Sprintf("invalid custom flag --%s: %v", name, err))
		}
		return boundFlag[T]{name, func() (*T, error) {
			if !f.Changed {
				return nil, nil
			}
			v, err := get(name)
			return &v, err
		}}
	case generatedFlag:
		if choice.name != "" {
			name = choice.name
		}
		if choice.help != "" {
			usage = choice.help
		}
		var zero T
		value := register(name, zero, usage)
		if required {
			_ = cmd.MarkFlagRequired(name)
		}
		if choice.name != "" {
			_ = cmd.Flags().SetAnnotation(name, apiFieldAnnotation, []string{field})
		}
		return boundFlag[T]{name, func() (*T, error) {
			if !cmd.Flags().Changed(name) {
				return nil, nil
			}
			return value, nil
		}}
	default:
		panic(fmt.Sprintf("%s: choose Default, Rename, Ignore or Custom for %s", cmd.Annotations[operationAnnotation], field))
	}
}

// Handwritten links an input to the flags consumed by a workflow. With no
// names the value comes from Go, e.g. a positional ID or a previous request.
func Handwritten(names ...string) flagChoice {
	return flagChoice{mode: handwrittenFlag, sources: names}
}

const workflowAnnotation = "rc:workflow-inputs"

func trackWorkflow(cmd *cobra.Command, id string) {
	if cmd.Annotations == nil {
		cmd.Annotations = map[string]string{}
	}
	if cmd.Annotations[operationAnnotation] != id {
		ids := strings.Fields(cmd.Annotations[manualOperationsAnnotation])
		cmd.Annotations = withOperations(cmd.Annotations, append(ids, id)...)
	}
	cmd.Annotations[workflowAnnotation] = strings.TrimSpace(cmd.Annotations[workflowAnnotation] + " " + id)
}

func (c flagChoice) checkSource(cmd *cobra.Command, field string, required bool) {
	switch c.mode {
	case ignoredFlag:
		if required {
			panic("cannot ignore required field " + field)
		}
	case handwrittenFlag:
		for _, name := range c.sources {
			if cmd.LocalNonPersistentFlags().Lookup(name) == nil {
				panic(fmt.Sprintf("%s: missing --%s for %s", cmd.Name(), name, field))
			}
		}
	default:
		panic(fmt.Sprintf("%s: choose Handwritten or Ignore for %s", cmd.Name(), field))
	}
}

// Workflow commands own validation, prompts and the request. An API-required
// property may come from a form, so it need not be a required Cobra flag.
func workflowFlag[T any](cmd *cobra.Command, choice flagChoice, field, usage string, required bool, register func(string, T, string) *T, get func(string) (T, error)) {
	if choice.mode == handwrittenFlag || choice.mode == ignoredFlag {
		choice.checkSource(cmd, field, required)
		return
	}
	bindFlag(cmd, choice, field, usage, false, register, get)
}
