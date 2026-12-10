package cli

import (
	"errors"
	"strings"
	"testing"

	"github.com/charmbracelet/huh"

	"github.com/revenuecat/cli/internal/api"
)

func TestPickerPageOverflowsWhenTruncated(t *testing.T) {
	if _, err := pickerPage(&api.Page[int]{Items: []int{1}, NextPage: "/x?starting_after=a"}, nil); !errors.Is(err, errPickerOverflow) {
		t.Fatalf("err = %v, want errPickerOverflow", err)
	}
	page, err := pickerPage(&api.Page[int]{Items: []int{1}}, nil)
	if err != nil || len(page.Items) != 1 {
		t.Fatalf("complete page: page=%v err=%v", page, err)
	}
	boom := errors.New("boom")
	if _, err := pickerPage[int](nil, boom); !errors.Is(err, boom) {
		t.Fatalf("err = %v, want passthrough", err)
	}
}

func TestPromptIDTitleUsesTheRightArticle(t *testing.T) {
	for noun, want := range map[string]string{
		"offering": "1,000+ offerings — enter an offering ID",
		"app":      "1,000+ apps — enter an app ID",
		"product":  "1,000+ products — enter a product ID",
	} {
		if got := promptIDTitle(noun); got != want {
			t.Errorf("promptIDTitle(%q) = %q, want %q", noun, got, want)
		}
	}
}

func TestTypedIDMapsEmptyInputToStandalone(t *testing.T) {
	standalone := &PickerItem{ID: "", Label: "Standalone (no offering)"}
	if got := typedID("  ", standalone); got != standalone.ID {
		t.Errorf("empty with standalone = %q, want %q", got, standalone.ID)
	}
	if got := typedID(" ofrng123 ", standalone); got != "ofrng123" {
		t.Errorf("typed ID = %q, want trimmed ofrng123", got)
	}
	if got := typedID("", nil); got != "" {
		t.Errorf("empty without standalone = %q, want empty", got)
	}
}

func TestIDSelectNamesTheNounWhileFiltering(t *testing.T) {
	var chosen string
	opts := []huh.Option[string]{huh.NewOption("Default", "ofrng1"), huh.NewOption("Annual", "ofrng2")}
	sel := idSelect("treatment offering", opts, &chosen)
	if !sel.GetFiltering() {
		t.Fatal("picker does not open in filter mode")
	}
	if view := sel.View(); !strings.Contains(view, "Select a treatment offering") {
		t.Errorf("view does not name the noun:\n%s", view)
	}
	if view := idSelect("offering", opts, &chosen).View(); !strings.Contains(view, "Select an offering") {
		t.Errorf("view does not name the noun with its article:\n%s", view)
	}
}
