package cli

import (
	"errors"
	"testing"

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
