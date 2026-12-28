package tui

import (
	"testing"
	"time"
)

func TestChartDateLabel(t *testing.T) {
	tests := []struct {
		name       string
		date       time.Time
		resolution string
		want       string
	}{
		{
			name:       "year",
			date:       time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC),
			resolution: "year",
			want:       "2025",
		},
		{
			name:       "year uppercase",
			date:       time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC),
			resolution: "Year",
			want:       "2024",
		},
		{
			name:       "quarter Q1",
			date:       time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC),
			resolution: "quarter",
			want:       "Q1 25",
		},
		{
			name:       "quarter Q2",
			date:       time.Date(2025, 4, 1, 0, 0, 0, 0, time.UTC),
			resolution: "quarter",
			want:       "Q2 25",
		},
		{
			name:       "quarter Q3",
			date:       time.Date(2025, 7, 1, 0, 0, 0, 0, time.UTC),
			resolution: "quarter",
			want:       "Q3 25",
		},
		{
			name:       "quarter Q4",
			date:       time.Date(2025, 10, 1, 0, 0, 0, 0, time.UTC),
			resolution: "Quarter",
			want:       "Q4 25",
		},
		{
			name:       "month",
			date:       time.Date(2025, 3, 1, 0, 0, 0, 0, time.UTC),
			resolution: "month",
			want:       "Mar 25",
		},
		{
			name:       "day",
			date:       time.Date(2025, 3, 15, 0, 0, 0, 0, time.UTC),
			resolution: "day",
			want:       "3/15",
		},
		{
			name:       "week",
			date:       time.Date(2025, 3, 15, 0, 0, 0, 0, time.UTC),
			resolution: "week",
			want:       "3/15",
		},
		{
			name:       "empty resolution defaults to day format",
			date:       time.Date(2025, 3, 15, 0, 0, 0, 0, time.UTC),
			resolution: "",
			want:       "3/15",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := chartDateLabel(tt.date, tt.resolution); got != tt.want {
				t.Errorf("chartDateLabel(%v, %q) = %q, want %q", tt.date.Format("2006-01-02"), tt.resolution, got, tt.want)
			}
		})
	}
}

func TestFmtCompact(t *testing.T) {
	tests := []struct {
		val  float64
		want string
	}{
		{0, "0"},
		{0.0025, "0.0025"},
		{0.005, "0.005"},
		{0.0125, "0.0125"},
		{0.025, "0.025"},
		{0.25, "0.25"},
		{0.5, "0.5"},
		{0.75, "0.75"},
		{1, "1"},
		{1.25, "1.25"},
		{1.5, "1.5"},
		{25, "25"},
		{437.53, "438"},
		{500, "500"},
		{999.9, "1K"},
		{1_000, "1K"},
		{1_250, "1.25K"},
		{1_500, "1.5K"},
		{1_000_000, "1M"},
		{1_250_000, "1.25M"},
		{2_500_000, "2.5M"},
	}

	for _, tt := range tests {
		if got := fmtCompact(tt.val); got != tt.want {
			t.Errorf("fmtCompact(%v) = %q, want %q", tt.val, got, tt.want)
		}
	}
}

func TestNiceTickRowsFmtCompact(t *testing.T) {
	tests := []struct {
		name   string
		maxVal float64
		want   []string
	}{
		{
			name:   "very small 0.015",
			maxVal: 0.015,
			want:   []string{"0", "0.0025", "0.005", "0.0075", "0.01", "0.0125", "0.015"},
		},
		{
			name:   "small 0.15",
			maxVal: 0.15,
			want:   []string{"0", "0.025", "0.05", "0.075", "0.1", "0.125", "0.15"},
		},
		{
			name:   "thousands 1500",
			maxVal: 1500,
			want:   []string{"0", "250", "500", "750", "1K", "1.25K", "1.5K"},
		},
		{
			name:   "millions 1.5e6",
			maxVal: 1.5e6,
			want:   []string{"0", "250K", "500K", "750K", "1M", "1.25M", "1.5M"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ticks := niceTickRows(tt.maxVal, 20, targetTicks)
			if len(ticks) != len(tt.want) {
				t.Fatalf("niceTickRows(%v) returned %d ticks, want %d", tt.maxVal, len(ticks), len(tt.want))
			}
			seen := make(map[string]bool, len(ticks))
			for i, tick := range ticks {
				got := fmtCompact(tick.val)
				if got != tt.want[i] {
					t.Errorf("tick[%d] (val=%v): fmtCompact = %q, want %q", i, tick.val, got, tt.want[i])
				}
				if seen[got] {
					t.Errorf("duplicate tick label %q for maxVal=%v", got, tt.maxVal)
				}
				seen[got] = true
			}
		})
	}
}

func TestFmtChartVal(t *testing.T) {
	tests := []struct {
		val  float64
		unit string
		want string
	}{
		{0, "$", "$0"},
		{0.5, "$", "$0.5"},
		{1.25, "$", "$1.25"},
		{0.5, "%", "0.5%"},
		{0.5, "", "0.5"},
	}

	for _, tt := range tests {
		if got := fmtChartVal(tt.val, tt.unit); got != tt.want {
			t.Errorf("fmtChartVal(%v, %q) = %q, want %q", tt.val, tt.unit, got, tt.want)
		}
	}
}

func TestMaxTickLabelWidth(t *testing.T) {
	// maxVal=1.5 with targetTicks=6 produces step=0.25 and ticks 0, 0.25, 0.5, 0.75, 1, 1.25, 1.5.
	// The widest formatted label is "$0.25" / "$0.75" / "$1.25" (5 chars).
	if got := maxTickLabelWidth(1.5, "$"); got != 5 {
		t.Errorf("maxTickLabelWidth(1.5, \"$\") = %d, want 5", got)
	}
}
