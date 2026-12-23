package config

import (
	"testing"

	"github.com/mimecast/dtail/internal/omode"
)

// TestPositionalQueryWithLineBreaks checks that a positional query is told
// from a file name also when a line break or a tab follows its select.
func TestPositionalQueryWithLineBreaks(t *testing.T) {
	for _, query := range []string{
		"select count($line)",
		"SELECT\n  count($line)\nfrom STATS",
		"from STATS select\tcount($line)",
		"from selected\nselect\r\ncount($line)",
	} {
		args := &Args{Mode: omode.MapClient}
		setupAdditionalArgs(args, []string{query, "app.log"})
		if args.QueryStr != query || args.What != "app.log" {
			t.Errorf("query %q: got query %q and files %q", query, args.QueryStr, args.What)
		}
	}
	for _, file := range []string{"selected.log", "select", "preselect.log"} {
		args := &Args{Mode: omode.MapClient}
		setupAdditionalArgs(args, []string{file})
		if args.QueryStr != "" || args.What != file {
			t.Errorf("file %q: got query %q and files %q", file, args.QueryStr, args.What)
		}
	}
}
