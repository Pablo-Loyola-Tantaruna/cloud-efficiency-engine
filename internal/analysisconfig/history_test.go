package analysisconfig

import (
	"strings"
	"testing"
)

func TestHistoryFromEnv(t *testing.T) {
	for _, tc := range []struct {
		name, hours, step string
		want              History
		errorPart         string
	}{
		{"defaults", "", "", History{168, 300}, ""},
		{"custom", "48", "60", History{48, 60}, ""},
		{"default step", "24", "", History{24, 300}, ""},
		{"default hours", "", "120", History{168, 120}, ""},
		{"exact boundary", "55", "18", History{55, 18}, ""},
		{"floor boundary", "657", "215", History{657, 215}, ""},
		{"range", "721", "300", History{}, "between 1 and 720"},
		{"zero", "0", "300", History{}, "between 1 and 720"},
		{"invalid step", "48", "14", History{}, "between 15 and 3600"},
		{"negative step", "48", "-1", History{}, "between 15 and 3600"},
		{"over interval limit", "327", "107", History{}, "exceed 11000"},
		{"bad number", "private-marker", "60", History{}, "ANALYSIS_LOOKBACK_HOURS must be an integer"},
		{"overflow", "9999999999999999999999", "60", History{}, "ANALYSIS_LOOKBACK_HOURS must be an integer"},
		{"invalid step text", "48", "60s", History{}, "ANALYSIS_STEP_SECONDS must be an integer"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := HistoryFromEnv(func(name string) string {
				switch name {
				case "ANALYSIS_LOOKBACK_HOURS":
					return tc.hours
				case "ANALYSIS_STEP_SECONDS":
					return tc.step
				default:
					t.Fatalf("unexpected setting: %s", name)
					return ""
				}
			})
			if tc.errorPart == "" {
				if err != nil || got != tc.want {
					t.Fatalf("got %+v, %v; want %+v", got, err, tc.want)
				}
			} else if err == nil || !strings.Contains(err.Error(), tc.errorPart) ||
				strings.Contains(err.Error(), "private-marker") || got != (History{}) {
				t.Fatalf("unexpected failure: %+v, %v", got, err)
			}
		})
	}
}
