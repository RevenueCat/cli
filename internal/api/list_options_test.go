package api

import "testing"

func TestListOptionsCursor(t *testing.T) {
	cases := map[string]struct {
		opts      *ListOptions
		wantLimit any
		wantAfter any
	}{
		"nil":         {nil, nil, nil},
		"empty":       {&ListOptions{}, nil, nil},
		"limit only":  {&ListOptions{Limit: 5}, 5, nil},
		"cursor only": {&ListOptions{StartingAfter: "x"}, nil, "x"},
		"both":        {&ListOptions{Limit: 5, StartingAfter: "x"}, 5, "x"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			limit, after := c.opts.cursor()
			var gotLimit, gotAfter any
			if limit != nil {
				gotLimit = *limit
			}
			if after != nil {
				gotAfter = *after
			}
			if gotLimit != c.wantLimit || gotAfter != c.wantAfter {
				t.Fatalf("cursor() = (%v, %v), want (%v, %v)", gotLimit, gotAfter, c.wantLimit, c.wantAfter)
			}
		})
	}
}
