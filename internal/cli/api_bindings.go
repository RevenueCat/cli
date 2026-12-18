package cli

import (
	"slices"
	"strings"

	"github.com/spf13/cobra"
)

const (
	manualOperationsAnnotation = "rc:manual-operations"
	interactiveAnnotation      = "rc:interactive-operations"
)

// Keep primary operations beside the command. Preserve consent and surface annotations.
func withOperations(annotations map[string]string, ids ...string) map[string]string {
	if annotations == nil {
		annotations = map[string]string{}
	}
	annotations[manualOperationsAnnotation] = strings.Join(ids, " ")
	return annotations
}

func bindCommand(cmd *cobra.Command, id string) *cobra.Command {
	cmd.Annotations = withOperations(cmd.Annotations, id)
	return cmd
}

var coverageNotes = map[string]string{
	"preview-audience":                  "The CLI accepts rules. Use rc api for a saved audience_uuid.",
	"list-customer-active-entitlements": "Available in the interactive customer browser.",
}

type commandCoverage struct {
	Commands     []string `json:"commands"`
	Experimental []string `json:"experimentalCommands,omitempty"`
	Interactive  []string `json:"interactiveCommands,omitempty"`
}

func (c commandCoverage) labels() []string {
	paths := slices.Clone(c.Commands)
	for _, path := range c.Experimental {
		paths = append(paths, path+" (experimental)")
	}
	for _, path := range c.Interactive {
		paths = append(paths, path+" (interactive)")
	}
	return paths
}

func apiBindings(root *cobra.Command) map[string]commandCoverage {
	bindings := map[string]commandCoverage{}
	var visit func(*cobra.Command)
	visit = func(cmd *cobra.Command) {
		if isDiscoverableRunnable(cmd) {
			path := commandPath(cmd)
			ids := cmd.Annotations[operationAnnotation] + " " + cmd.Annotations[manualOperationsAnnotation]
			for _, id := range strings.Fields(ids) {
				c := bindings[id]
				if isExperimental(cmd) {
					c.Experimental = append(c.Experimental, path)
				} else {
					c.Commands = append(c.Commands, path)
				}
				bindings[id] = c
			}
			for _, id := range strings.Fields(cmd.Annotations[interactiveAnnotation]) {
				c := bindings[id]
				c.Interactive = append(c.Interactive, path)
				bindings[id] = c
			}
		}
		for _, child := range cmd.Commands() {
			visit(child)
		}
	}
	visit(root)
	for _, c := range bindings {
		slices.Sort(c.Commands)
		slices.Sort(c.Experimental)
		slices.Sort(c.Interactive)
	}
	return bindings
}
