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
