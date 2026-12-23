package session

import (
	"reflect"
	"testing"

	"github.com/mimecast/dtail/internal/config"
	"github.com/mimecast/dtail/internal/logtime"
	"github.com/mimecast/dtail/internal/omode"
)

func TestTimeRangeReachesReadCommands(t *testing.T) {
	t.Parallel()
	timeRange, err := logtime.ParseRange("2026-12-23 12:30..13:00")
	if err != nil {
		t.Fatal(err)
	}
	args := config.Args{TimeRange: timeRange}
	options := args.SerializeOptions()
	parsed, _, err := config.DeserializeOptions([]string{options})
	if err != nil || parsed[config.TimeRangeOption] != timeRange.String() {
		t.Fatalf("options %q parsed as %v, %v", options, parsed, err)
	}

	const query = "select count(*) from STATS"
	for _, tc := range []struct {
		name string
		spec Spec
		want []string
	}{
		{"grep", Spec{Mode: omode.GrepClient, Files: []string{"/a"}, Options: options, Regex: "x"},
			[]string{"grep:" + options + " /a regex:default x"}},
		{"query", Spec{Mode: omode.MapClient, Files: []string{"/a"}, Options: options, Query: query, Regex: "x"},
			[]string{"map:" + options + " " + query, "cat:" + options + " /a regex:default x"}},
		{"query with timeout", Spec{Mode: omode.MapClient, Files: []string{"/a"}, Options: options, Query: query,
			Regex: "x", Timeout: 5},
			[]string{"map:" + options + " " + query, "timeout 5 cat:" + options + " /a regex:default x"}},
	} {
		if !tc.spec.HasTimeRange() {
			t.Errorf("%s: HasTimeRange() = false", tc.name)
		}
		if got, err := tc.spec.Commands(); err != nil || !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: %q, %v, want %q", tc.name, got, err, tc.want)
		}
	}
	if (Spec{Options: "plain=true:max=1"}).HasTimeRange() {
		t.Error("HasTimeRange() = true without a range")
	}
}
