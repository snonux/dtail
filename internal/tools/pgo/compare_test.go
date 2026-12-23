package pgo

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/mimecast/dtail/internal/mapr"
)

// TestComparePerformanceSkipsServerCommands checks that a run for all commands,
// the default, does not end with an error because dtail and dserver can not be
// timed.
func TestComparePerformanceSkipsServerCommands(t *testing.T) {
	commands := []string{"dcat", "dgrep", "dmap", "dtail", "dserver"}
	dir := t.TempDir()
	for _, command := range commands {
		for _, name := range []string{command, command + "-baseline"} {
			if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"), 0o700); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := comparePerformance(&Config{OutputDir: dir, Commands: commands}); err != nil {
		t.Fatal(err)
	}
}

func TestBaselineCommandsIncludeThoseOfTheWorkload(t *testing.T) {
	for _, tt := range []struct{ commands, want []string }{
		{[]string{"dcat"}, []string{"dcat"}},
		{[]string{"dtail"}, []string{"dtail", "dserver"}},
		{[]string{"dserver"}, []string{"dserver", "dcat", "dgrep", "dmap"}},
		{[]string{"dgrep", "dserver"}, []string{"dgrep", "dserver", "dcat", "dmap"}},
	} {
		if got := baselineCommands(tt.commands); !slices.Equal(got, tt.want) {
			t.Errorf("baselineCommands(%v) = %v, want %v", tt.commands, got, tt.want)
		}
	}
}

func TestCSVWorkloadQueryReadsCSV(t *testing.T) {
	query, err := mapr.NewQuery(csvWorkloadQuery, nil)
	if err != nil {
		t.Fatal(err)
	}
	if query.LogFormat != "csv" {
		t.Fatalf("log format %q, want csv", query.LogFormat)
	}
}
