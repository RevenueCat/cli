package cli

import (
	"errors"
	"fmt"
	"strings"

	"github.com/charmbracelet/huh"

	"github.com/revenuecat/cli/internal/api"
	"github.com/revenuecat/cli/internal/output"
	"github.com/revenuecat/cli/internal/tui"
)

// PickerItem is a selectable entry in an interactive ID picker.
type PickerItem struct {
	ID    string
	Label string // shown in the huh.Select; should be human-readable
}

// pickerListOptions bounds what a picker fetches; longer lists fall back to a typed ID.
var pickerListOptions = api.ListOptions{Limit: api.MaxListLimit}

// errPickerOverflow means a picker's list had more than pickerListOptions.Limit items.
var errPickerOverflow = errors.New("too many items to pick from")

// pickerPage passes through a picker's list call, turning a truncated page into errPickerOverflow.
func pickerPage[T any](page *api.Page[T], err error) (*api.Page[T], error) {
	if err == nil && page.NextPage != "" {
		return nil, errPickerOverflow
	}
	return page, err
}

// requireID resolves a resource ID from an optional positional argument or an
// interactive searchable picker. It mirrors requireProject exactly:
//
//   - arg non-empty          → return as-is, no network call
//   - arg empty + TTY        → fetch items, show searchable picker
//   - arg empty + --no-input/--json → error: "<noun> ID is required"
//
// Pass argAt(args, i) as arg so commands with multiple positional IDs follow
// the same pattern regardless of how many positions they need.
func requireID(rt *Runtime, arg, noun string, fetch func() ([]PickerItem, error)) (string, error) {
	if arg != "" {
		return arg, nil
	}
	if !rt.CanPrompt() {
		return "", fmt.Errorf("%s ID is required", noun)
	}
	return pickID(rt, noun, fetch, nil)
}

// pickID shows the picker for a fetched list, or prompts for a typed ID when
// fetch reports errPickerOverflow. A non-nil standalone is offered first and
// preselected, and is returned without prompting when the list is empty.
func pickID(rt *Runtime, noun string, fetch func() ([]PickerItem, error), standalone *PickerItem) (string, error) {
	items, err := fetch()
	if errors.Is(err, errPickerOverflow) {
		return promptID(noun, standalone)
	}
	if err != nil {
		return "", fmt.Errorf("listing %ss: %w", noun, err)
	}
	defaultID := ""
	switch {
	case standalone != nil:
		if len(items) == 0 {
			return standalone.ID, nil
		}
		items = append([]PickerItem{*standalone}, items...)
		defaultID = standalone.ID
	case len(items) == 0:
		return "", fmt.Errorf("no %ss found — pass an ID explicitly", noun)
	case len(items) == 1:
		rt.Out.Info(fmt.Sprintf("Only one %s available: %s", noun, items[0].Label))
		return items[0].ID, nil
	}
	return selectID(rt, noun, items, defaultID)
}

func promptIDTitle(noun string) string {
	return fmt.Sprintf("%s+ %ss — enter %s ID", api.Thousands(api.MaxListLimit), noun, withArticle(noun))
}

// withArticle prefixes noun with "a" or "an", for example "an offering".
func withArticle(noun string) string {
	if noun != "" && strings.ContainsRune("aeiou", rune(noun[0])) {
		return "an " + noun
	}
	return "a " + noun
}

// promptID asks for an ID by typing it; the value is not validated here. With
// a non-nil standalone, empty input selects it instead of being rejected.
func promptID(noun string, standalone *PickerItem) (string, error) {
	var id string
	in := huh.NewInput().Title(promptIDTitle(noun)).Value(&id)
	if standalone != nil {
		in.Description("Leave empty for " + standalone.Label)
	} else {
		in.Validate(tui.Required(noun + " ID"))
	}
	if err := tui.Form(false).Field(in).Run(); err != nil {
		return "", err
	}
	return typedID(id, standalone), nil
}

// typedID trims a typed ID, mapping empty input to standalone when one is offered.
func typedID(input string, standalone *PickerItem) string {
	id := strings.TrimSpace(input)
	if id == "" && standalone != nil {
		return standalone.ID
	}
	return id
}

// selectID shows the searchable picker for a fetched list and echoes the
// choice. defaultID pre-highlights a matching item — pass "" for none. Callers
// own the fetch and any synthetic entries (e.g. a "no selection" row).
func selectID(rt *Runtime, noun string, items []PickerItem, defaultID string) (string, error) {
	opts := make([]huh.Option[string], len(items))
	for i, item := range items {
		opts[i] = huh.NewOption(output.SanitizeLine(item.Label), item.ID)
	}
	chosen := defaultID
	if err := tui.Form(false).Field(idSelect(noun, opts, &chosen)).Run(); err != nil {
		return "", err
	}
	for _, item := range items {
		if item.ID == chosen {
			label := noun
			if label != "" {
				label = strings.ToUpper(label[:1]) + label[1:]
			}
			rt.Out.Answer(label, item.Label)
			break
		}
	}
	return chosen, nil
}

// idSelect builds the filterable select for selectID. While the user filters,
// huh draws the filter input in place of the title, so the description also
// names the noun.
func idSelect(noun string, opts []huh.Option[string], value *string) *huh.Select[string] {
	prompt := "Select " + withArticle(noun)
	return huh.NewSelect[string]().
		Title(prompt).
		Description(prompt + "  ·  Type to filter  ·  Enter to confirm").
		Options(opts...).
		Filtering(true).
		Value(value)
}

// argAt returns args[i] if i is a valid index, otherwise "".
//
// Use this to pass optional positional arguments into requireID:
//
//	offeringID, err := requireID(rt, argAt(args, 0), "offering", fetchOfferings)
//	packageID,  err := requireID(rt, argAt(args, 1), "package",  fetchPackages)
func argAt(args []string, i int) string {
	if i < len(args) {
		return args[i]
	}
	return ""
}
