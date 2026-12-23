package clients

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/mimecast/dtail/internal/config"
	"github.com/mimecast/dtail/internal/omode"
)

var (
	shortTail  = config.Args{Mode: omode.TailClient, What: "/var/log/app.log", RegexStr: "OLD", RegexInvert: true}
	shortSwap  = config.Args{Mode: omode.TailClient, What: "/var/log/app.log", QueryStr: switchTestQuery}
	shortGrep  = config.Args{Mode: omode.GrepClient, What: "/var/log/app.log", RegexStr: "OLD", RegexInvert: true}
	shortCat   = config.Args{Mode: omode.CatClient, What: "/var/log/app.log"}
	shortMap   = config.Args{Mode: omode.MapClient, What: "/var/log/app.log", QueryStr: switchTestQuery}
	shortEvery = []config.Args{shortTail, shortSwap, shortGrep, shortCat, shortMap, builderTestArgs("/var/log/app.log")}
)

// parserOf returns the parser the control loop reads a line of args with.
func parserOf(args config.Args) func(config.Args, string) (interactiveCommand, error) {
	if isQueryBuilder(args) {
		return parseBuilderCommand
	}
	return parseInteractiveCommand
}

// TestShortFormsAreTheSameEverywhere checks that the short forms mean the
// same command in every interactive client and in the query builder.
func TestShortFormsAreTheSameEverywhere(t *testing.T) {
	for _, args := range shortEvery {
		for line, want := range map[string]string{
			"?": "help", ":h": "help", ":he": "help", "q": "quit", ":q": "quit", ":qui": "quit",
			":s": "show", ":p": "probe", ":fie": "fields", ":files": "showfiles", ":fil": "showfiles",
			":help": "help", ":show": "show", ":quit": "quit", ":probe": "probe", ":fields": "fields",
		} {
			command, err := parseTerminalLine(args, line, parserOf(args))
			if err != nil || command.kind != want {
				t.Errorf("mode %s builder %v: %q is %q, err %v; want %q", args.Mode, args.QueryBuilder, line,
					command.kind, err, want)
			}
		}
		for _, line := range []string{":files /tmp/b.log", ":fil /tmp/b.log", ":r --files /tmp/b.log"} {
			command, err := parseTerminalLine(args, line, parserOf(args))
			if err != nil || command.next.What != "/tmp/b.log" {
				t.Errorf("mode %s builder %v: %q reads %q, err %v", args.Mode, args.QueryBuilder, line, command.next.What, err)
			}
		}
		for _, line := range []string{":f", ":fi"} {
			if _, err := parseTerminalLine(args, line, parserOf(args)); err == nil ||
				err.Error() != line+" can be :fields or :files" {
				t.Errorf("mode %s: %q: %v", args.Mode, line, err)
			}
		}
	}
}

// TestFilterShortForm checks /regex and / in every client: the lines that
// match, or all of them, whatever --invert said before; a query has no lines
// to filter and says what to use.
func TestFilterShortForm(t *testing.T) {
	for _, tt := range []struct {
		args         config.Args
		line, kind   string
		value, regex string
		wantErr      string
	}{
		{args: shortTail, line: "/WARN|ERROR ", kind: "tail", value: "WARN|ERROR"},
		{args: shortTail, line: "/", kind: "tail", value: "."},
		{args: shortSwap, line: "/it's", kind: "tail", value: "it's"},
		{args: shortGrep, line: `/it's \d+ "ms"`, kind: "reload", regex: `it's \d+ "ms"`},
		{args: shortGrep, line: "/-x", kind: "reload", regex: "-x"},
		{args: shortGrep, line: "/", kind: "reload"},
		{args: shortTail, line: "/(", wantErr: "invalid regex"},
		{args: shortTail, line: "/\xff", wantErr: "not valid UTF-8"},
		{args: shortGrep, line: "/\xff", wantErr: "not valid UTF-8"},
		{args: shortCat, line: "/ERROR", wantErr: errFilterInCat.Error()},
		{args: shortMap, line: "/ERROR", wantErr: errFilterInQuery.Error()},
		{args: builderTestArgs("/a.log"), line: "/ERROR", wantErr: errFilterInQuery.Error()},
	} {
		command, err := parseTerminalLine(tt.args, tt.line, parserOf(tt.args))
		if tt.wantErr != "" {
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("mode %s %q: err %v, want %q", tt.args.Mode, tt.line, err, tt.wantErr)
			}
			continue
		}
		if err != nil || command.kind != tt.kind || command.value != tt.value ||
			(tt.kind == "reload" && (command.next.RegexStr != tt.regex || command.next.RegexInvert)) {
			t.Errorf("mode %s %q: %+v, err %v", tt.args.Mode, tt.line, command, err)
		}
	}
	// The where clause the message names is one the parser takes.
	_, where, _ := strings.Cut(errFilterInQuery.Error(), "e.g. ")
	if err := checkQuerySpec(shortMap, "from STATS select count($line) "+where); err != nil {
		t.Errorf("suggested clause %q: %v", where, err)
	}
}

// TestUnknownCommandSuggestions checks what a line that is no command is
// answered with.
func TestUnknownCommandSuggestions(t *testing.T) {
	for _, tt := range []struct {
		args       config.Args
		line, want string
	}{
		{shortTail, ":feilds", `unknown command ":feilds": did you mean :fields?`},
		{shortGrep, ":reloadx", `unknown command ":reloadx": did you mean :reload?`},
		{shortGrep, ":exit", `unknown command ":exit": did you mean :quit?`},
		{shortGrep, ":SHOW", `unknown command ":SHOW": did you mean :show?`},
		{shortTail, ":tial", `unknown command ":tial": did you mean :tail?`},
		{shortTail, ":bogus", `unknown command ":bogus"`},
		{shortTail, ":", `unknown command ":"`},
		{shortTail, "quit", `unknown command "quit": did you mean :quit?`},
		{shortTail, "ERROR", `unknown command "ERROR": to see only the lines matching it type / in front of it`},
		{shortTail, switchTestQuery, "to run a query type :query in front of it"},
		{shortMap, switchTestQuery, "to run a query type :query in front of it"},
		{shortGrep, "from here", "type / in front of it"},
		{shortCat, "ERROR", `unknown command "ERROR"`},
		{shortGrep, ":tail x", errTailCommandUnsupported.Error()},
		{shortCat, ":query x", errQueryCommandUnsupported.Error()},
		{builderTestArgs("/a.log"), ":hlep", `unknown command ":hlep": did you mean :help?`},
		{builderTestArgs("/a.log"), "quit", `"quit" is no query: type :quit`},
	} {
		_, err := parseTerminalLine(tt.args, tt.line, parserOf(tt.args))
		if err == nil || !strings.HasSuffix(err.Error(), tt.want) {
			t.Errorf("mode %s %q: %v, want %q", tt.args.Mode, tt.line, err, tt.want)
		}
	}
}

// TestFullCommandsReachTheParserAsTyped checks that expanding changes no
// line that is a whole command, or a query in the builder.
func TestFullCommandsReachTheParserAsTyped(t *testing.T) {
	for _, line := range []string{`  :reload --regex foo\ `, ":query  a  b", ":tail\tx", ":reload"} {
		if got, err := expandControlLine(shortTail, line); err != nil || got != line {
			t.Errorf("%q became %q, err %v", line, got, err)
		}
	}
	if got, err := expandControlLine(builderTestArgs("/a"), " from x "); err != nil || got != " from x " {
		t.Errorf("a query became %q, err %v", got, err)
	}
	if got, err := expandControlLine(shortGrep, `:rel --regex foo\ `); err != nil || got != `:reload --regex foo\ ` {
		t.Errorf("short :reload became %q, err %v", got, err)
	}
}

// TestFilesCommandAnswer checks :files alone in a session with and without
// files, and that it leaves an explicit pause alone.
func TestFilesCommandAnswer(t *testing.T) {
	for files, want := range map[string]string{
		"/a.log,/b.log": "files=/a.log,/b.log\n",
		"":              "no files yet: type :files PATH to read some\n",
	} {
		client, _ := newBuilderTestClient(files)
		var tty bytes.Buffer
		if quit, err := client.handleInteractiveLine(&tty, ":files", client.newInteractivePause()); quit || err != nil {
			t.Fatalf("quit %v err %v", quit, err)
		}
		if tty.String() != want {
			t.Errorf("files %q: %q, want %q", files, tty.String(), want)
		}
	}
}

// TestCompleteFilesCommand checks Tab on :files: the command from :fil on,
// and its value as that of :reload --files, with the cursor inside the line.
func TestCompleteFilesCommand(t *testing.T) {
	client := newPauseTestClient(newPausingTestLogger())
	client.Args = shortGrep
	for _, tt := range []struct {
		line string
		pos  int
		want string
		at   int
	}{
		{":fil", 4, ":files ", 7},
		{"  :fil", 6, "  :files ", 9},
		{":fi", 3, ":fields ", 8},
		{":files ", 7, ":files /var/log/app.log", 23},
		{":files", 6, ":files ", 7},
		{":sh", 3, ":show", 5},
	} {
		if got := client.completeTerminalLine(nil, tt.line, tt.pos); got.line != tt.want || got.pos != tt.at {
			t.Errorf("%q at %d: %q at %d, want %q at %d", tt.line, tt.pos, got.line, got.pos, tt.want, tt.at)
		}
	}
}

// TestJSONControlHasNoShortForms checks that the JSON control channel keeps
// its commands: a short form is an unknown command there, and its
// completion does not know :files.
func TestJSONControlHasNoShortForms(t *testing.T) {
	for _, line := range []string{":files /a.log", "/ERROR", "?", ":q", ":s"} {
		if _, err := parseInteractiveCommand(shortTail, line); err == nil {
			t.Errorf("the shared parser takes %q", line)
		}
	}
	client := newPauseTestClient(newPausingTestLogger())
	client.Args = shortGrep
	if got := client.completeEditorLine(nil, ":fil", 4); got.line != ":fil" {
		t.Errorf("the shared completion takes :fil: %q", got.line)
	}
	if text, err := json.Marshal(controlCommandNames(shortGrep)); err != nil || strings.Contains(string(text), "files") {
		t.Errorf("commands %s, err %v", text, err)
	}
}

// summaryCatalog has a table with more fields than a screen has rows.
func summaryCatalog() catalogSnapshot {
	fields := map[string][]string{}
	for i := range 40 {
		fields[fmt.Sprintf("f%02d", i)] = []string{"1"}
	}
	snap := fieldsCatalog
	snap.Formats = map[string]catalogFormat{
		"default":   {Tables: map[string]map[string][]string{"BIG": fields}, Variables: map[string][]string{"$hostname": {"a"}}},
		"generickv": {Tables: map[string]map[string][]string{"": {"user": {"alice"}}}},
	}
	return snap
}

// TestFieldsSummaryOnSmallScreens checks that :fields lists a line per table
// only where the whole listing does not fit the terminal.
func TestFieldsSummaryOnSmallScreens(t *testing.T) {
	snap, now := summaryCatalog(), time.Unix(100, 0)
	screen := newEditorScreen(nil)
	full := fieldsLines(snap, "", now)
	if !fitsScreen(full, screen) || !fitsScreen(full, nil) {
		t.Fatal("a screen of unknown size does not take the full listing")
	}
	screen.setHeight(24)
	if fitsScreen(full, screen) {
		t.Fatal("40 fields fit 24 rows")
	}
	screen.setHeight(60)
	if !fitsScreen(full, screen) {
		t.Fatal("40 fields do not fit 60 rows")
	}
	screen.setWidth(4)
	if fitsScreen(full, screen) {
		t.Fatal("wrapped lines are counted as one row")
	}

	lines := fieldsSummary(snap, now)
	var text []string
	for _, line := range lines {
		text = append(text, line.String())
	}
	got := strings.Join(text, "\n")
	for _, want := range []string{"\n  table BIG: f00, f01, ", "\n  $variables: $hostname\n",
		"\nlog format generickv:\n  fields: user \"alice\"\n", "\n" + fieldsSummaryHint} {
		if !strings.Contains(got, want) {
			t.Errorf("summary lacks %q:\n%s", want, got)
		}
	}
	if painted := testInteractiveStyle().fields(lines); stripANSI(painted) != got {
		t.Errorf("painted summary reads\n%s\nwant\n%s", stripANSI(painted), got)
	}
}
