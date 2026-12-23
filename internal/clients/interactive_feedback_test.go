package clients

import (
	"bytes"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/mimecast/dtail/internal/clients/clientlog"
	"github.com/mimecast/dtail/internal/config"
	"github.com/mimecast/dtail/internal/omode"

	"golang.org/x/term"
)

// TestReloadRejectsNegativeNumbers: no numeric :reload flag has a meaning for
// a number below zero, and "applied successfully" was the answer to one.
func TestReloadRejectsNegativeNumbers(t *testing.T) {
	current := config.Args{Mode: omode.GrepClient, What: "/var/log/app.log", RegexStr: "ERROR"}
	for _, flagName := range []string{"before", "after", "max"} {
		_, err := parseInteractiveCommand(current, ":reload --"+flagName+" -1")
		if want := "--" + flagName + " must not be negative, got -1"; err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("--%s -1: error %v, want %q", flagName, err, want)
		}
		if _, err := parseInteractiveCommand(current, ":reload --"+flagName+" 0"); err != nil {
			t.Fatalf("--%s 0: %v", flagName, err)
		}
	}
}

// TestInvalidQueryIsSaidOnce: the error of an invalid :query names the
// problem once, whether the parser's own error starts with "invalid query"
// or not.
func TestInvalidQueryIsSaidOnce(t *testing.T) {
	current := config.Args{Mode: omode.TailClient, What: "/var/log/app.log"}
	for _, query := range []string{"from STATS select", "nonsense", "from STATS select count($line) limit x"} {
		_, err := parseInteractiveCommand(current, ":query "+query)
		if err == nil {
			t.Fatalf("query %q accepted", query)
		}
		message := err.Error()
		if strings.Count(message, "invalid query") != 1 || strings.Contains(message, "failed to parse query tokens") {
			t.Fatalf("query %q: error %q, want one \"invalid query\" and no internals", query, message)
		}
	}
}

// TestInteractiveSessionWithoutFilesReadsNothing: interactive serverless
// dtail without files on a terminal starts a session without a workload
// instead of failing to read "-"; with a pipe, a file, a query or in another
// mode the spec is the one of NewSessionSpec.
func TestInteractiveSessionWithoutFilesReadsNothing(t *testing.T) {
	base := config.Args{Mode: omode.TailClient, Serverless: true, InteractiveQuery: true}
	tests := []struct {
		name   string
		change func(*config.Args)
		piped  bool
		want   []string
	}{
		{name: "terminal"},
		{name: "pipe", piped: true, want: []string{probeStdin}},
		{name: "file", change: func(a *config.Args) { a.What = "app.log" }, want: []string{"app.log"}},
		{name: "not interactive", change: func(a *config.Args) { a.InteractiveQuery = false }, want: []string{probeStdin}},
		{name: "dcat", change: func(a *config.Args) { a.Mode = omode.CatClient }, want: []string{probeStdin}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			args := base
			if tt.change != nil {
				tt.change(&args)
			}
			spec := interactiveSessionSpec(args, func() bool { return tt.piped })
			if !slices.Equal(spec.Files, tt.want) {
				t.Fatalf("files = %q, want %q", spec.Files, tt.want)
			}
			if commands, err := spec.Commands(); err != nil || (len(commands) == 0) != (len(tt.want) == 0) {
				t.Fatalf("commands = %q, %v for files %q", commands, err, tt.want)
			}
		})
	}
}

// flushRecordingLogger writes "flushed" to the terminal of the test, in place
// of the buffered lines a logger writes there when flushed.
type flushRecordingLogger struct {
	clientlog.NopLogger
	tty *bytes.Buffer
}

func (l *flushRecordingLogger) Flush() { l.tty.WriteString("flushed\n") }

// TestSwitchMessagesFollowTheOldOutput: what the session printed before
// :tail, :query or :reload is written out before the message that the new
// filter is on, not below it.
func TestSwitchMessagesFollowTheOldOutput(t *testing.T) {
	for line, message := range map[string]string{
		":tail WARN":                 "following lines",
		":query " + switchTestQuery:  "query applied",
		":reload --regex WARN|ERROR": "reload applied",
	} {
		t.Run(line, func(t *testing.T) {
			var tty bytes.Buffer
			c, _ := newSwitchTestClient(t, config.Args{What: "/var/log/app.log", RegexStr: "ERROR"})
			c.loggers.Client = &flushRecordingLogger{tty: &tty}
			command, err := parseInteractiveCommand(c.Args, line)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := c.runInteractiveCommand(&tty, command); err != nil {
				t.Fatal(err)
			}
			if got := tty.String(); !strings.HasPrefix(got, "flushed\n") || !strings.Contains(got, message) {
				t.Fatalf("written %q, want the flushed output, then %q", got, message)
			}
		})
	}
}

// TestLineIsRedrawnAfterStop: after Ctrl-Z and fg the line being edited is
// drawn again; in the background (bg) the terminal is the shell's.
func TestLineIsRedrawnAfterStop(t *testing.T) {
	var screen bytes.Buffer
	terminal := term.NewTerminal(struct {
		io.Reader
		io.Writer
	}{strings.NewReader("sho"), &screen}, "dtail> ")
	// The line has to be on the screen: x/term draws it with its first key.
	if _, err := terminal.ReadLine(); err == nil {
		t.Fatal("a line without Enter was read")
	}
	screen.Reset()
	mode := &recordingMode{background: true}
	e := &interactiveEditor{terminal: terminal, mode: mode}
	e.redrawAfterStop()
	if screen.Len() != 0 {
		t.Fatalf("in the background %q was drawn", screen.String())
	}
	mode.background = false
	e.redrawAfterStop()
	if !strings.Contains(screen.String(), "dtail> sho") {
		t.Fatalf("drawn %q, want the line", screen.String())
	}
}
