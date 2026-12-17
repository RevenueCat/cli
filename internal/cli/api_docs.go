package cli

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/revenuecat/cli/internal/apispec"
	"github.com/revenuecat/cli/internal/output"
)

func addAPIDocs(parent *cobra.Command) {
	var tag string
	var unmapped bool
	list := &cobra.Command{
		Use:   "list",
		Short: "List bundled API v2 operations",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return listAPIOperations(cmd, tag, "", unmapped)
		},
	}
	example := &cobra.Command{
		Use:     "example <operation-id>",
		Short:   "Print a JSON request body using examples from the spec",
		Example: "  rc api example create-audience",
		Args:    cobra.ExactArgs(1),
		RunE:    showAPIOperation,
	}
	example.Flags().String("variant", "", "named request example or oneOf model from the spec")
	list.Flags().StringVar(&tag, "tag", "", "filter by API tag, e.g. Customer")
	list.Flags().BoolVar(&unmapped, "unmapped", false, "only operations without a registered CLI command")
	parent.AddCommand(
		example, list,
		&cobra.Command{
			Use:   "search <term>",
			Short: "Find API operations by name, path, tag, summary or CLI command",
			Args:  cobra.ExactArgs(1),
			RunE: func(cmd *cobra.Command, args []string) error {
				return listAPIOperations(cmd, "", args[0], false)
			},
		},
		&cobra.Command{
			Use:   "models",
			Short: "List bundled API schema names",
			Args:  cobra.NoArgs,
			RunE: func(cmd *cobra.Command, _ []string) error {
				c, err := apispec.Load()
				if err != nil {
					return err
				}
				names := slices.Sorted(maps.Keys(c.Components.Schemas))
				t := output.Table{Columns: []string{"MODEL"}, Raw: names}
				for _, name := range names {
					t.Rows = append(t.Rows, []string{name})
				}
				return RuntimeFrom(cmd.Context()).Out.RenderTable(t)
			},
		},
		&cobra.Command{
			Use:     "model <name>",
			Short:   "Print a model's OpenAPI schema as JSON",
			Example: "  rc api model CustomerEvent",
			Args:    cobra.ExactArgs(1),
			RunE: func(cmd *cobra.Command, args []string) error {
				c, err := apispec.Load()
				if err != nil {
					return err
				}
				schema, ok := c.Components.Schemas[args[0]]
				if !ok {
					return usageError{fmt.Errorf("unknown model %q. Run rc api models to list names", args[0])}
				}
				return RuntimeFrom(cmd.Context()).Out.RenderJSON(schema)
			},
		},
		&cobra.Command{
			Use:     "describe <operation-id>",
			Short:   "Show parameters, scopes and response models",
			Example: "  rc api describe list-customer-events",
			Args:    cobra.ExactArgs(1),
			RunE:    showAPIOperation,
		},
	)
}

type apiEntry struct {
	apispec.Summary
	Public   bool     `json:"public"`
	Client   bool     `json:"client"`
	Commands []string `json:"commands"`
	Note     string   `json:"note,omitempty"`
}

func listAPIOperations(cmd *cobra.Command, tag, term string, unmapped bool) error {
	rt := RuntimeFrom(cmd.Context())
	bindings := apiBindings(cmd.Root())
	c, err := apispec.Load()
	if err != nil {
		return err
	}
	items := []apiEntry{}
	terms := strings.Fields(strings.ToLower(term))
	t := output.Table{Columns: []string{"OPERATION", "METHOD", "PATH", "COMMANDS"}, Empty: "no matching operations"}
	for _, id := range slices.Sorted(maps.Keys(c.Operations)) {
		var op apispec.Summary
		if err := json.Unmarshal(c.Operations[id], &op); err != nil {
			return err
		}
		if tag != "" && !slices.ContainsFunc(op.Tags, func(s string) bool { return strings.EqualFold(s, tag) }) {
			continue
		}
		paths := bindings[id]
		text := strings.ToLower(strings.Join([]string{op.ID, op.Method, op.Path, op.Title, strings.Join(op.Tags, " "), strings.Join(paths, " ")}, " "))
		if slices.ContainsFunc(terms, func(word string) bool { return !strings.Contains(text, word) }) {
			continue
		}
		if unmapped && len(paths) > 0 {
			continue
		}
		items = append(items, apiEntry{Summary: op, Public: slices.Contains(c.Public, id), Client: slices.Contains(c.Client, id), Commands: append([]string{}, paths...), Note: coverageNotes[id]})
		t.Rows = append(t.Rows, []string{id, op.Method, op.Path, strings.Join(paths, ", ")})
	}
	t.Raw = items
	return rt.Out.RenderTable(t)
}

func showAPIOperation(cmd *cobra.Command, args []string) error {
	rt := RuntimeFrom(cmd.Context())
	c, err := apispec.Load()
	if err != nil {
		return err
	}
	raw, ok := c.Operations[args[0]]
	if !ok {
		return usageError{fmt.Errorf("unknown operation %q. Run rc api list to see bundled operations", args[0])}
	}
	var op apispec.Operation
	if err := json.Unmarshal(raw, &op); err != nil {
		return err
	}
	if cmd.Name() == "example" {
		if len(op.RequestBody.Content) == 0 {
			return usageError{fmt.Errorf("%s has no request body", op.ID)}
		}
		variant, _ := cmd.Flags().GetString("variant")
		body := c.Example(op, variant)
		if body == nil {
			return usageError{fmt.Errorf("no complete example for %s. Run rc api describe %s --json", op.ID, op.ID)}
		}
		return rt.Out.RenderJSON(body)
	}
	paths := apiBindings(cmd.Root())[op.ID]
	if rt.Out.IsJSON() {
		var detail map[string]any
		dec := json.NewDecoder(strings.NewReader(string(raw)))
		dec.UseNumber()
		if err := dec.Decode(&detail); err != nil {
			return err
		}
		detail["commands"] = append([]string{}, paths...)
		if note := coverageNotes[op.ID]; note != "" {
			detail["note"] = note
		}
		return rt.Out.Render(detail)
	}
	card := output.Card{Title: op.Title, Subtitle: op.Method + " " + op.Path}
	if len(paths) > 0 {
		section := output.CardSection{Heading: "CLI commands"}
		for _, path := range paths {
			section.Lines = append(section.Lines, output.CardLine{Value: path})
		}
		if note := coverageNotes[op.ID]; note != "" {
			section.Lines = append(section.Lines, output.CardLine{Value: note})
		}
		card.Sections = append(card.Sections, section)
	}
	if len(op.Scopes) > 0 {
		card.Sections = append(card.Sections, output.CardSection{Heading: "Permissions", Lines: []output.CardLine{{Value: strings.Join(op.Scopes, ", ")}}})
	}
	if len(op.Parameters) > 0 {
		table := &output.CardTable{Columns: []string{"PARAMETER", "IN", "TYPE", "REQUIRED"}}
		for _, p := range op.Parameters {
			required := "no"
			if p.Required {
				required = "yes"
			}
			table.Rows = append(table.Rows, []string{p.Name, p.In, apiSchemaLabel(p.Schema), required})
		}
		card.Sections = append(card.Sections, output.CardSection{Heading: "Parameters", Table: table})
	}
	bodies := output.CardSection{Heading: "JSON models"}
	if media, ok := op.RequestBody.Content["application/json"]; ok {
		bodies.Lines = append(bodies.Lines, output.CardLine{Key: "Request", Value: apiSchemaLabel(media.Schema)})
	}
	for _, code := range slices.Sorted(maps.Keys(op.Responses)) {
		body := op.Responses[code]
		label := body.Description
		if body.Ref != "" {
			label = strings.TrimPrefix(body.Ref, "#/components/responses/")
		}
		if media, ok := body.Content["application/json"]; ok {
			label = apiSchemaLabel(media.Schema)
		}
		bodies.Lines = append(bodies.Lines, output.CardLine{Key: code, Value: label})
	}
	card.Sections = append(card.Sections, bodies)
	return rt.Out.RenderCard(card)
}

func apiSchemaLabel(s apispec.Schema) string {
	if s.Ref != "" {
		return s.Model()
	}
	label := strings.Trim(string(s.Type), "\"")
	if len(s.Enum) > 0 {
		label = fmt.Sprint(s.Enum)
	}
	if s.Format != "" {
		label += " (" + s.Format + ")"
	}
	if len(s.Default) > 0 {
		label += " default " + string(s.Default)
	}
	if label == "" {
		return "see --json"
	}
	return label
}
