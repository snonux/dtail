package clients

import (
	"fmt"
	"io"
	"math/rand"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/term"

	"github.com/mimecast/dtail/internal/config"
	"github.com/mimecast/dtail/internal/omode"
)

// testScreen is a terminal with a scrollback for the sequences the dock
// writes.
type testScreen struct {
	t             *testing.T
	width, height int
	rows          [][]rune
	scrollback    []string
	row, column   int // from 0; column may be width: the next rune wraps
	top, bottom   int
	saved         [2]int
}

func newTestScreen(t *testing.T, width, height int) *testScreen {
	s := &testScreen{t: t, width: width, height: height, bottom: height - 1}
	s.rows = make([][]rune, height)
	for i := range s.rows {
		s.rows[i] = blankRow(width)
	}
	return s
}

// printTo writes text to w, a dock or screen that cannot fail.
func printTo(w io.Writer, text string) { _, _ = io.WriteString(w, text) }

func blankRow(width int) []rune { return []rune(strings.Repeat(" ", width)) }

func (s *testScreen) Write(p []byte) (int, error) {
	eachPart(string(p), s.sequence, s.char)
	return len(p), nil
}

func (s *testScreen) char(r rune) {
	if r == '\n' {
		s.lineFeed()
		return
	}
	if r < ' ' {
		s.t.Errorf("control character %q reached the terminal", r)
		return
	}
	if s.column == s.width {
		s.column = 0
		s.lineFeed()
	}
	s.rows[s.row][s.column] = r
	s.column++
}

func (s *testScreen) lineFeed() {
	if s.row != s.bottom {
		s.row = min(s.row+1, s.height-1)
		return
	}
	if s.top == 0 {
		s.scrollback = append(s.scrollback, strings.TrimRight(string(s.rows[0]), " "))
	}
	copy(s.rows[s.top:s.bottom], s.rows[s.top+1:s.bottom+1])
	s.rows[s.bottom] = blankRow(s.width)
}

func (s *testScreen) sequence(sequence string) {
	switch sequence {
	case "\x1b7":
		s.saved = [2]int{s.row, s.column}
		return
	case "\x1b8":
		s.row, s.column = s.saved[0], s.saved[1]
		return
	case "\x1b[?25l", "\x1b[?25h":
		return
	}
	var numbers []int
	for _, field := range strings.Split(sequence[2:len(sequence)-1], ";") {
		n, _ := strconv.Atoi(field)
		numbers = append(numbers, n)
	}
	switch sequence[len(sequence)-1] {
	case 'm':
	case 'r':
		s.top, s.bottom, s.row, s.column = 0, s.height-1, 0, 0
		if len(numbers) == 2 {
			s.top, s.bottom = numbers[0]-1, numbers[1]-1
		}
	case 'H':
		s.row, s.column = min(numbers[0], s.height)-1, numbers[1]-1
	case 'K':
		s.rows[s.row] = blankRow(s.width)
	case 'J':
		from := s.row
		if numbers[0] == 2 {
			from = 0
		}
		for ; from < s.height; from++ {
			s.rows[from] = blankRow(s.width)
		}
	default:
		s.t.Errorf("unexpected sequence %q", sequence)
	}
}

func (s *testScreen) line(row int) string { return strings.TrimRight(string(s.rows[row]), " ") }

// text returns the lines of scrollback and screen that hold something.
func (s *testScreen) text() []string {
	all := append([]string(nil), s.scrollback...)
	for row := range s.rows {
		all = append(all, s.line(row))
	}
	var filled []string
	for _, line := range all {
		if line != "" {
			filled = append(filled, line)
		}
	}
	return filled
}

func openTestDock(t *testing.T, width, height int) (*dock, *testScreen) {
	t.Helper()
	screen := newTestScreen(t, width, height)
	d := newDock(screen, dockLook{}, width, height)
	d.open(func() dockStatus {
		return dockStatus{state: dockLive, parts: []string{"6 servers", "/var/log/app.log"},
			keys: "? helps", placeholder: "type here"}
	})
	t.Cleanup(d.close)
	return d, screen
}

func screenOf(d *dock, look func()) {
	d.mu.Lock()
	defer d.mu.Unlock()
	look()
}

// TestDockKeepsBarAndInputBelowOutput prints more lines than fit: the bar
// and the input row stay, and the output scrolls above them.
func TestDockKeepsBarAndInputBelowOutput(t *testing.T) {
	d, screen := openTestDock(t, 60, 12)
	for i := 0; i < 30; i++ {
		printTo(d, fmt.Sprintf("line %d\n", i))
	}
	screenOf(d, func() {
		if got := screen.line(9); got != "line 29" {
			t.Errorf("last output row = %q", got)
		}
		if got := screen.line(10); !strings.HasPrefix(got, "[LIVE] 6 servers | /var/log/app.log") || !strings.HasSuffix(got, "? helps") {
			t.Errorf("bar = %q", got)
		}
		if got := screen.line(11); got != "> type here" {
			t.Errorf("input = %q", got)
		}
		if screen.row != 11 || screen.column != 2 {
			t.Errorf("cursor at %d,%d, want in the input", screen.row, screen.column)
		}
	})
}

// TestDockPrintsEveryLineOnce opens and closes panels between output of all
// widths: scrollback and screen hold each line once, in order, and after
// close nothing of the dock is left.
func TestDockPrintsEveryLineOnce(t *testing.T) {
	const width = 50
	random := rand.New(rand.NewSource(1))
	d, screen := openTestDock(t, width, 14)
	var want []string
	for i := 0; i < 400; i++ {
		switch random.Intn(6) {
		case 0:
			d.show(strings.Repeat("panel\n", 1+random.Intn(12)), 0)
		case 1:
			d.add("panel", time.Minute)
		case 2:
			d.closePanel()
		}
		line := fmt.Sprintf("%03d%s", i, strings.Repeat("x", random.Intn(2*width)))
		for rest := line; ; rest = rest[width:] {
			if len(rest) <= width {
				want = append(want, rest)
				break
			}
			want = append(want, rest[:width])
		}
		// In pieces, as a writer may cut a line anywhere.
		cut := random.Intn(len(line))
		printTo(d, line[:cut])
		printTo(d, line[cut:]+"\n")
	}
	d.close()
	got := screen.text()
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		for i := range want {
			if i >= len(got) || got[i] != want[i] {
				t.Fatalf("row %d of %d (want %d): got %q, want %q", i, len(got), len(want), got[min(i, len(got)-1)], want[i])
			}
		}
		t.Fatalf("%d rows too many: %q", len(got)-len(want), got[len(want):])
	}
	if screen.top != 0 || screen.bottom != screen.height-1 {
		t.Errorf("scroll region %d-%d left behind", screen.top, screen.bottom)
	}
}

// TestDockCloseKeepsUnfinishedLine: output without a line break at its end
// is not lost, and later output goes to the terminal as it is.
func TestDockCloseKeepsUnfinishedLine(t *testing.T) {
	d, screen := openTestDock(t, 60, 12)
	printTo(d, "whole\nhalf")
	d.close()
	printTo(d, "after")
	if got := strings.Join(screen.text(), "|"); got != "whole|half|after" {
		t.Errorf("screen = %q", got)
	}
}

// TestDockOpenKeepsTheScreen: what the shell printed goes to the
// scrollback, without the empty rows below it.
func TestDockOpenKeepsTheScreen(t *testing.T) {
	screen := newTestScreen(t, 60, 12)
	printTo(screen, "$ ls\n")
	screen.column = 0
	printTo(screen, "$ dtail\n")
	screen.column = 0
	d := newDock(screen, dockLook{}, 60, 12)
	d.open(func() dockStatus { return dockStatus{} })
	defer d.close()
	screenOf(d, func() {
		if got := strings.Join(screen.scrollback, "|"); got != "$ ls|$ dtail|" {
			t.Errorf("scrollback = %q", got)
		}
	})
}

func TestDockSuspendAndResume(t *testing.T) {
	d, screen := openTestDock(t, 60, 12)
	printTo(d, "before\n")
	d.suspend()
	if got := strings.Join(screen.text(), "|"); got != "before" {
		t.Errorf("suspended screen = %q", got)
	}
	printTo(d, "meanwhile\n")
	d.resume()
	printTo(d, "behind\n")
	screenOf(d, func() {
		if got := screen.line(0) + "|" + screen.line(1); got != "before|behind" {
			t.Errorf("resumed screen = %q", got)
		}
		if got := screen.line(11); got != "> type here" {
			t.Errorf("input = %q", got)
		}
	})
	d.close()
	d.resume()
	if d.drawing {
		t.Error("a closed dock was resumed")
	}
}

func TestDockResize(t *testing.T) {
	d, screen := openTestDock(t, 60, 20)
	for i := 0; i < 30; i++ {
		printTo(d, fmt.Sprintf("line %d\n", i))
	}
	d.show(strings.Repeat("panel\n", 15), 0)
	screenOf(d, func() { *screen = *newTestScreen(t, 45, 10) })
	d.resize(45, 10)
	screenOf(d, func() {
		if got := screen.line(9); got != "> type here" {
			t.Errorf("input = %q", got)
		}
		if got := screen.line(2); got != "line 29" {
			t.Errorf("last output row = %q", got)
		}
		if got := screen.line(3); got != "| panel" {
			t.Errorf("first panel row = %q", got)
		}
	})
}

func TestDockPanel(t *testing.T) {
	d, screen := openTestDock(t, 60, 12)
	printTo(d, "output\n")
	d.suggest(":show\n:tail")
	d.add("answer", 0)
	d.suggest(":show")
	screenOf(d, func() {
		if got := screen.line(8) + screen.line(9); got != "| answer" {
			t.Errorf("panel = %q, want the answer alone", got)
		}
	})
	d.show("over", time.Millisecond)
	d.tick(dockStatus{}, time.Now().Add(time.Second))
	screenOf(d, func() {
		if len(d.panel.rows) != 0 {
			t.Errorf("panel %q is open after its time", d.panel.rows)
		}
	})
	d.show(strings.Repeat("row\n", 50), 0)
	screenOf(d, func() {
		if got := screen.line(9); got != "| ... 44 more lines, a larger window shows them" {
			t.Errorf("last panel row = %q", got)
		}
		if got := screen.line(0); got != "output" {
			t.Errorf("output row = %q", got)
		}
	})
	if !d.closePanel() || d.closePanel() {
		t.Error("closePanel() did not report the open panel once")
	}
}

// TestDockLineFollowsTerminal types into a Terminal and compares the line
// put together from what it draws with the one it returns.
func TestDockLineFollowsTerminal(t *testing.T) {
	for _, tt := range []struct{ name, keys, want string }{
		{"typed", ":query from STATS", ":query from STATS"},
		{"wide runes", "/größe 日本", "/größe 日本"},
		{"backspace", "abcd\x7f\x7fx", "abx"},
		{"insert", "acd\x1b[D\x1b[Db", "abcd"},
		{"start and end", "bc\x01a\x05d", "abcd"},
		{"delete word", "one two\x17three", "one three"},
		{"clear to end", "one two\x01\x1b[C\x1b[C\x1b[C\x0b", "one"},
		{"clear", "one two\x05\x15x", "x"},
		{"long", strings.Repeat("0123456789", 200), strings.Repeat("0123456789", 200)},
	} {
		t.Run(tt.name, func(t *testing.T) {
			d := newDock(newTestScreen(t, 80, 24), dockLook{}, 80, 24)
			typed := ""
			writer := dockLineWriter{d: d, onLine: func(line string) { typed = line }}
			terminal := term.NewTerminal(editorTTY{Reader: strings.NewReader(tt.keys), Writer: writer}, "")
			if err := terminal.SetSize(dockEditorWidth, 24); err != nil {
				t.Fatal(err)
			}
			_, _ = terminal.ReadLine() // ends with EOF, the line stays on the screen
			if typed != tt.want || d.typed() != tt.want {
				t.Errorf("line = %q, want %q", typed, tt.want)
			}
		})
	}
}

func TestDockInputShowsTheCursor(t *testing.T) {
	line := dockLine{cells: []rune("0123456789abcdef"), cursor: 16}
	for _, tt := range []struct {
		cursor int
		want   string
		column int
	}{{16, "> 789abcdef", 12}, {0, "> 012345678", 3}, {15, "> 6789abcde", 12}} {
		line.cursor = tt.cursor
		text, column := dockLook{}.input(line, "", 12)
		if column > 12 || column < 3 {
			t.Errorf("cursor %d: column %d is outside the row", tt.cursor, column)
		}
		if tt.cursor != 15 && (text != tt.want || column != tt.column) {
			t.Errorf("cursor %d: %q at %d, want %q at %d", tt.cursor, text, column, tt.want, tt.column)
		}
	}
}

func TestSanitizeOutput(t *testing.T) {
	for _, tt := range []struct{ in, want string }{
		{"plain", "plain"},
		{"\x1b[31mred\x1b[0m", "\x1b[31mred\x1b[0m"},
		{"a\tb", "a       b"},
		{"\x1b[31ma\tb", "\x1b[31ma       b"},
		{"up\x1b[2A\x1b[2Jdown", "updown"},
		{"title\x1b]0;x\x07!", "title!"},
		{"bell\a\r\x7f\u0085", "bell"},
		{"open\x1b[12", "open"},
		{"last\x1b", "last"},
		{"größe\x1b[Kx", "größex"},
	} {
		got := sanitizeOutput(tt.in)
		if got != tt.want {
			t.Errorf("sanitizeOutput(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
	if n := textColumns("\x1b[1;31m日本\x1b[0m!"); n != 5 {
		t.Errorf("textColumns() = %d, want 5", n)
	}
}

func TestCutAndWrapColumns(t *testing.T) {
	if got := cutColumns("\x1b[31mabcdef\x1b[0m", 4); got != "\x1b[31mabc…\x1b[0m" {
		t.Errorf("cutColumns() = %q", got)
	}
	got := wrapColumns("  one \x1b[31mtwo three\x1b[0m four", 10)
	want := []string{"  one \x1b[31mtwo", "  \x1b[31mthree\x1b[0m", "  four"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("wrapColumns() = %q, want %q", got, want)
	}
}

func TestDockBar(t *testing.T) {
	status := dockStatus{state: dockPaused, parts: []string{"6 of 6 servers", "/var/log/app.log", "/ERROR/"}, keys: "? helps"}
	for _, tt := range []struct {
		width  int
		notice string
		want   string
	}{
		{80, "", "[PAUSED] 6 of 6 servers | /var/log/app.log | /ERROR/"},
		{45, "", "[PAUSED] 6 of 6 servers | /var/log/app.log …"},
		{60, "changed", "[PAUSED] 6 of 6 servers | /var/log/app.log | /ERR…"},
	} {
		got := dockLook{}.bar(status, 5, tt.notice, tt.width)
		if textColumns(got) != tt.width || !strings.HasPrefix(got, tt.want) || !strings.Contains(got, tt.notice) {
			t.Errorf("bar at %d columns = %q (%d), want %q", tt.width, got, textColumns(got), tt.want)
		}
	}
	colored := dockLook{style: newInteractiveStyle(&config.ClientConfig{TermColorsEnable: true})}.bar(status, 0, "", 80)
	if !strings.Contains(colored, "\x1b[") || textColumns(colored) != 80 {
		t.Errorf("colored bar = %q", colored)
	}
}

func TestDockWorkloadText(t *testing.T) {
	for _, tt := range []struct {
		mode omode.Mode
		spec SessionSpec
		want string
	}{
		{omode.TailClient, SessionSpec{Regex: "."}, "every line"},
		{omode.TailClient, SessionSpec{Regex: "ERROR"}, "/ERROR/"},
		{omode.GrepClient, SessionSpec{Regex: "ERROR", RegexInvert: true}, "not /ERROR/"},
		{omode.GrepClient, SessionSpec{Regex: ".", RegexInvert: true}, "no line (--invert)"},
		{omode.CatClient, SessionSpec{Regex: "x"}, "every line"},
		{omode.MapClient, SessionSpec{Query: "from STATS"}, "from STATS"},
	} {
		if got := workloadText(config.Args{Mode: tt.mode}, tt.spec); got != tt.want {
			t.Errorf("workloadText(%v, %+v) = %q, want %q", tt.mode, tt.spec, got, tt.want)
		}
	}
}

func TestDockCommandList(t *testing.T) {
	tail := config.Args{Mode: omode.TailClient}
	var plain *interactiveStyle
	for _, tt := range []struct {
		args  config.Args
		line  string
		first []string
	}{
		{tail, ":q", []string{":quit", ":query"}},
		{tail, ":qu", []string{":query", ":quit"}},
		{tail, ":fi", []string{":files", ":fields"}},
		{config.Args{Mode: omode.CatClient}, ":t", nil},
		{tail, "text", nil},
		{tail, ":query from", nil},
	} {
		var names []string
		for _, row := range strings.Split(plain.commandList(tt.args, tt.line), "\n") {
			if row != "" {
				names = append(names, strings.Fields(row)[0])
			}
		}
		if strings.Join(names, " ") != strings.Join(tt.first, " ") {
			t.Errorf("commandList(%q) = %q, want %q", tt.line, names, tt.first)
		}
	}
}

func TestDockAnswers(t *testing.T) {
	d, _ := openTestDock(t, 80, 24)
	answers := dockAnswers{d: d}
	printTo(answers, "short\n")
	if d.notice != "short" || len(d.panel.rows) != 0 {
		t.Errorf("a short answer: notice %q, panel %q", d.notice, d.panel.rows)
	}
	printTo(answers, "one\ntwo\n")
	if len(d.panel.rows) != 2 || d.panel.until.IsZero() || d.notice != "" {
		t.Errorf("a longer answer: %+v, notice %q", d.panel, d.notice)
	}
	printTo(answers, "1\n2\n3\n4\n")
	if len(d.panel.rows) != 6 {
		t.Errorf("a listing behind an answer: %q", d.panel.rows)
	}
}
