package profile

import (
	"flag"
	"io"
	"slices"
	"testing"
)

func parseTestFlags(t *testing.T, args ...string) (*Config, error) {
	t.Helper()
	flags := flag.NewFlagSet("profile", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	return parseFlags(flags, args)
}

func TestCommandsFlagSelectsTheRuns(t *testing.T) {
	tests := []struct {
		args        []string
		quick, full []string
	}{
		{nil, []string{"dcat", "dgrep", "dmap"},
			[]string{"dcat", "dcat", "dgrep", "dgrep", "dmap", "dmap", "dmap"}},
		{[]string{"-commands", "dcat"}, []string{"dcat"}, []string{"dcat", "dcat"}},
		{[]string{"-commands", "dgrep, dcat,dcat"}, []string{"dcat", "dgrep"},
			[]string{"dcat", "dcat", "dgrep", "dgrep"}},
	}
	names := func(runs []profileRun) (cmds []string) {
		for _, run := range runs {
			cmds = append(cmds, run.cmd)
		}
		return cmds
	}
	for _, tt := range tests {
		cfg, err := parseTestFlags(t, tt.args...)
		if err != nil {
			t.Fatalf("%q: %v", tt.args, err)
		}
		if got := names(selectRuns(quickRuns(cfg, "log", "csv"), cfg.Commands)); !slices.Equal(got, tt.quick) {
			t.Errorf("%q: quick mode runs %q, want %q", tt.args, got, tt.quick)
		}
		if got := names(selectRuns(fullRuns(cfg), cfg.Commands)); !slices.Equal(got, tt.full) {
			t.Errorf("%q: full mode runs %q, want %q", tt.args, got, tt.full)
		}
	}
}

func TestCommandsFlagRejectsUnknownCommands(t *testing.T) {
	for _, list := range []string{"dtail", "dcat,", "dcat,dserver"} {
		if _, err := parseTestFlags(t, "-commands", list); err == nil {
			t.Errorf("-commands %q is accepted", list)
		}
	}
}
