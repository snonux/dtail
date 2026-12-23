package cli

import (
	"flag"
	"io"
	"testing"
)

// TestFlagNames: a flag with capitals is also set by its dashed name, and
// counts as set under either.
func TestFlagNames(t *testing.T) {
	for _, argv := range [][]string{
		{"-noColor", "-logLevel", "debug", "-query", "x"},
		{"--no-color", "--log-level=debug", "--query", "x"},
	} {
		fs := flag.NewFlagSet("test", flag.ContinueOnError)
		fs.SetOutput(io.Discard)
		noColor := fs.Bool("noColor", false, "")
		level := fs.String("logLevel", "info", "")
		query := fs.String("query", "", "")
		BindFlagNames(fs)
		if err := fs.Parse(argv); err != nil {
			t.Fatal(err)
		}
		if !*noColor || *level != "debug" || *query != "x" {
			t.Errorf("%v: noColor %v, logLevel %q, query %q", argv, *noColor, *level, *query)
		}
		for _, name := range []string{"noColor", "no-color", "logLevel", "log-level", "query"} {
			if !FlagWasSet(fs, name) {
				t.Errorf("%v: %s does not count as set", argv, name)
			}
		}
	}
}
