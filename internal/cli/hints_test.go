package cli

import (
	"strings"
	"testing"

	"github.com/mimecast/dtail/internal/config"
)

func TestArgumentHints(t *testing.T) {
	const noFiles = "no files given, name them with --files PATH"
	for _, tt := range []struct {
		name, client string
		args         config.Args
		set          []string
		positional   []string
		piped, quiet bool // stdin holds data; stderr is no terminal
		want         string
	}{
		{name: "complete", client: "dgrep", args: config.Args{What: "a.log"}, set: []string{"grep"}},
		{name: "no files", client: "dcat", args: config.Args{ServersStr: "web1"}, quiet: true, want: "dcat: " + noFiles},
		{name: "piped to a server", client: "dcat", args: config.Args{ServersStr: "web1"}, piped: true, want: "dcat: " + noFiles},
		{name: "stdin", client: "dgrep", args: config.Args{Serverless: true}, set: []string{"grep"}, piped: true},
		{name: "local without stdin", client: "dgrep", args: config.Args{Serverless: true}, set: []string{"grep"}, want: "dgrep: " + noFiles},
		{name: "interactive", client: "dtail", args: config.Args{InteractiveQuery: true}},
		{name: "query builder", client: "dmap"},
		{name: "health check", client: "dtailhealth"},
		{name: "no pattern", client: "dgrep", args: config.Args{What: "a.log"}, set: []string{"files"},
			want: "dgrep: no --grep REGEX given, every line is printed"},
		{name: "one file", client: "dgrep", args: config.Args{What: "a.log"}, positional: []string{"a.log"},
			want: "dgrep: no --grep REGEX given, every line is printed"},
		{name: "like grep", client: "dgrep", args: config.Args{What: "time out,a.log"}, positional: []string{"time out", "a.log"},
			want: `dgrep: no --grep REGEX given, so "time out" is read as a file: write --grep 'time out' for the pattern`},
		{name: "no pattern in a script", client: "dgrep", args: config.Args{What: "a.log"}, quiet: true},
		{name: "no pattern, plain", client: "dgrep", args: config.Args{What: "a.log", Plain: true}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			set := func(flag string) bool { return strings.Contains(strings.Join(tt.set, " "), flag) }
			got := strings.Join(argumentHints(tt.client, tt.args, set, tt.positional, tt.piped, !tt.quiet), "\n")
			if got != tt.want {
				t.Errorf("hints = %q, want %q", got, tt.want)
			}
		})
	}
}
