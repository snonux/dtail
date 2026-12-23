package clients

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/term"

	"github.com/mimecast/dtail/internal/clients/connectors"
	"github.com/mimecast/dtail/internal/clients/handlers"
	"github.com/mimecast/dtail/internal/config"
	"github.com/mimecast/dtail/internal/io/prompt"
	"github.com/mimecast/dtail/internal/omode"
	"github.com/mimecast/dtail/internal/protocol"
)

// rowTerm keeps the rows of a terminal that knows \n, \r and \x1b[K.
type rowTerm struct {
	rows []string
}

func (r *rowTerm) Write(p []byte) (int, error) {
	if len(r.rows) == 0 {
		r.rows = []string{""}
	}
	s := strings.ReplaceAll(string(p), "\r\x1b[K", "\x01")
	for _, c := range s {
		last := len(r.rows) - 1
		switch c {
		case '\x01':
			r.rows[last] = ""
		case '\n':
			r.rows = append(r.rows, "")
		default:
			r.rows[last] += string(c)
		}
	}
	return len(p), nil
}

func TestLiveLineLeavesTheHostKeyQuestion(t *testing.T) {
	tty := &rowTerm{}
	var asking atomic.Bool
	line := &liveLine{tty: tty, output: tty, width: func() int { return 80 }, prompting: asking.Load}
	line.draw("[###] 10%")
	asking.Store(true)
	p := prompt.New("Encountered 1 unknown hosts: 'b'\nDo you want to trust these hosts", nil)
	p.SetOutput(liveQuestion{line})
	p.Add(prompt.Answer{Long: "yes", Short: "y"})
	in, out := io.Pipe()
	done := make(chan struct{})
	go func() { p.Ask(in); close(done) }()
	waitUntil(t, func() bool {
		line.mu.Lock()
		defer line.mu.Unlock()
		return len(tty.rows) > 1 && strings.Contains(tty.rows[1], "trust")
	})
	line.draw("[####] 20%")
	line.clear(false)
	got := append([]string(nil), tty.rows...)
	_, _ = out.Write([]byte("y\n"))
	<-done
	if len(got) != 2 || got[0] != "Encountered 1 unknown hosts: 'b'" || !strings.Contains(got[1], "Do you want to trust") {
		t.Errorf("the screen while the question is asked: %q", got)
	}
	// The terminal echoed the answer's line break; the line goes on.
	_, _ = tty.Write([]byte("\n"))
	asking.Store(false)
	line.draw("[#####] 30%")
	if last := tty.rows[len(tty.rows)-1]; last != "[#####] 30%" {
		t.Errorf("last row after the answer = %q, want the live line", last)
	}
}

func waitUntil(t *testing.T, done func() bool) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); !done(); time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("timeout")
		}
	}
}

func typeIntoDock(t *testing.T, paste, then string, builder bool) (*interactiveEditor, *interactivePause, []string) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	c := &baseClient{Args: config.Args{Mode: omode.TailClient, InteractiveQuery: true, QueryBuilder: builder}}
	pause := c.newInteractivePause()
	keys := &editInput{joinPaste: builder}
	e := &interactiveEditor{pause: pause, keys: keys, mode: noTTYMode{}, screen: newEditorScreen(io.Discard), builder: builder}
	d := newDock(io.Discard, dockLook{}, 80, 24)
	e.dock = d
	e.dockStatus = func() dockStatus { return dockStatus{} }
	keys.r = dockKeys{File: r, e: e}
	pause.docked = true
	e.terminal = term.NewTerminal(editorTTY{Reader: keys, Writer: dockLineWriter{d: d}}, "")
	e.terminal.AutoCompleteCallback = func(line string, pos int, key rune) (string, int, bool) { return "", 0, false }
	_ = e.terminal.SetSize(dockEditorWidth, 24)
	first, paste, _ := strings.Cut(paste, "|")
	_, _ = w.WriteString(first)
	defer func() { _ = r.Close() }()
	lines := make(chan string, 10)
	go func() {
		for {
			line, err := e.terminal.ReadLine()
			if err != nil && !errors.Is(err, term.ErrPasteIndicator) {
				close(lines)
				return
			}
			lines <- line
		}
	}()
	time.Sleep(200 * time.Millisecond)
	_, _ = w.WriteString(paste)
	time.Sleep(200 * time.Millisecond)
	_, _ = w.WriteString(then)
	time.Sleep(300 * time.Millisecond)
	_ = w.Close()
	var got []string
	for l := range lines {
		got = append(got, l)
	}
	return e, pause, got
}

type noTTYMode struct{}

func (noTTYMode) reapply() error   { return nil }
func (noTTYMode) restore() error   { return nil }
func (noTTYMode) foreground() bool { return false }

func TestDockPasteWithControlCharacters(t *testing.T) {
	// Ctrl-C needs a typed line, or the test process gets the SIGINT.
	e, _, _ := typeIntoDock(t, "x|\x1b[200~foo\x03bar\x1b[201~", "\x03 baz\n", true)
	if e.keys.pasting {
		t.Error("the editor is stuck in paste mode: the end marker was dropped")
	}
	_, pause, _ := typeIntoDock(t, "|\x1b[200~foo\x13bar\x1b[201~", "\n", false)
	if pause.paused {
		t.Error("a pasted 0x13 paused the output")
	}
	_, _, got := typeIntoDock(t, "|\x1b[200~foo\x0cbar\x1b[201~", "\n", false)
	if len(got) != 1 || got[0] != "foo bar" {
		t.Errorf("pasted form feed: %q, want a blank for it", got)
	}
}

func TestDockGrow(t *testing.T) {
	d, screen := openTestDock(t, 60, 12)
	for i := 0; i < 100; i++ {
		printTo(d, fmt.Sprintf("line %d\n", i))
	}
	screenOf(d, func() { *screen = *newTestScreen(t, 60, 40) })
	d.resize(60, 40)
	screenOf(d, func() {
		if got := screen.line(37); got != "line 99" {
			t.Errorf("last output row %q; rows used %d of %d", got, d.used, d.bottom)
		}
	})
}

func TestDockShrink(t *testing.T) {
	d, screen := openTestDock(t, 60, 40)
	for i := 0; i < 100; i++ {
		printTo(d, fmt.Sprintf("line %d\n", i))
	}
	screenOf(d, func() { *screen = *newTestScreen(t, 60, 12) })
	d.resize(60, 12)
	screenOf(d, func() {
		if len(screen.scrollback) != 0 {
			t.Errorf("%d lines went into the scrollback again", len(screen.scrollback))
		}
		if got := screen.line(9); got != "line 99" {
			t.Errorf("last output row %q", got)
		}
	})
}

func TestRunHistoryKeepsShortForms(t *testing.T) {
	args := config.Args{Mode: omode.MapClient, QueryBuilder: true}
	parses := func(line string) bool {
		_, err := parseTerminalLine(args, line, parseBuilderCommand)
		return err == nil
	}
	got := runHistory([]string{":files /var/log/a.log", "?", "nonsense", ":h"}, parses)
	if want := []string{":files /var/log/a.log", "?", ":h"}; !slices.Equal(got, want) {
		t.Errorf("history %q, want %q", got, want)
	}
}

func TestExplainsOnlyResultsOfCompleteReads(t *testing.T) {
	completed := handlers.SessionOutcome{Completed: true}
	unreadable := handlers.SessionOutcome{Completed: true, Failures: []string{protocol.CommandFailurePermission}}
	for name, tc := range map[string]struct {
		status  int
		err     error
		outcome handlers.SessionOutcome
		want    bool
	}{
		"complete":        {outcome: completed, want: true},
		"not connected":   {status: 1},
		"interrupted":     {err: context.Canceled, outcome: completed},
		"unreadable file": {outcome: unreadable},
		"cut short":       {},
	} {
		c, _ := newSwitchTestClient(t, tailSwitchArgs())
		if err := c.commitSessionSpec(SessionSpec{Query: switchTestQuery}, 5); err != nil {
			t.Fatal(err)
		}
		c.connections = []connectors.Connector{&retryTestConnector{server: "srv1",
			handler: &statusTestHandler{outcome: tc.outcome}}}
		c.finish(tc.err, tc.status)
		if c.readCompletely != tc.want {
			t.Errorf("%s: readCompletely = %t, want %t", name, c.readCompletely, tc.want)
		}
	}
}

func TestWideRows(t *testing.T) {
	d := newDock(io.Discard, dockLook{}, 81, 24)
	// 120 wide runes: 40 per row of 81 columns, so 3 rows.
	if got := d.rowsOf(strings.Repeat("日", 121)); got != 4 {
		t.Errorf("121 wide runes at 81 columns: %d rows, a terminal takes 4", got)
	}
	if got := textColumns("✅🚀❌"); got != 6 {
		t.Errorf("emoji: %d columns, want 6", got)
	}
}

// wideScreen is testScreen for runes of two columns, which wrap whole.
type wideScreen struct{ *testScreen }

func (s wideScreen) Write(p []byte) (int, error) {
	eachPart(string(p), s.sequence, func(r rune) {
		wide := r >= 0x2E80 || r == 0x2705
		if wide && s.column == s.width-1 {
			s.column = s.width
		}
		s.char(r)
		if wide {
			s.rows[s.row][s.column] = ' '
			s.column++
		}
	})
	return len(p), nil
}

func TestWideLinesAreOverwritten(t *testing.T) {
	for name, text := range map[string]string{
		"CJK at an odd width":     strings.Repeat("日", 60) + "END", // 123 columns, 41 wide: 20 per row
		"emoji outside the table": strings.Repeat("✅ok ", 16) + "END",
	} {
		t.Run(name, func(t *testing.T) {
			screen := newTestScreen(t, 41, 12)
			d := newDock(wideScreen{screen}, dockLook{}, 41, 12)
			d.open(func() dockStatus { return dockStatus{} })
			defer d.close()
			printTo(d, text+"\n")
			printTo(d, "next line\n")
			screenOf(d, func() {
				if all := strings.Join(screen.text(), ""); !strings.Contains(all, "END") {
					t.Errorf("the end of the line was overwritten: %q", all)
				}
			})
		})
	}
}
