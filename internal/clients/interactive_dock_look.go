package clients

import (
	"fmt"
	"path"
	"strings"

	"github.com/mimecast/dtail/internal/config"
	"github.com/mimecast/dtail/internal/omode"
)

// dockStatus is what the status bar shows of the session.
type dockStatus struct {
	// state is the word at its start: LIVE, PAUSED, ...
	state dockState
	// parts are the facts of the session, the most important first.
	parts []string
	// keys are the keys that help now.
	keys string
	// placeholder is what the empty input row says.
	placeholder string
}

type dockState int

const (
	dockLive dockState = iota
	dockReady
	dockPaused
	dockIdle
	dockBuilding
	dockAsking
)

var dockStates = map[dockState]struct{ word, color string }{
	dockLive:     {"LIVE", "\x1b[0;1;38;5;16;48;5;78m"},
	dockReady:    {"READY", "\x1b[0;1;38;5;16;48;5;78m"},
	dockPaused:   {"PAUSED", "\x1b[0;1;38;5;16;48;5;221m"},
	dockIdle:     {"IDLE", "\x1b[0;1;38;5;16;48;5;221m"},
	dockBuilding: {"NEW QUERY", "\x1b[0;1;38;5;16;48;5;117m"},
	dockAsking:   {"QUESTION", "\x1b[0;1;38;5;16;48;5;221m"},
}

// The colors of the bar. The rest of the dock uses the theme of the
// interactive output.
const (
	dockBarColor    = "\x1b[0;38;5;252;48;5;236m"
	dockBarDimColor = "\x1b[0;38;5;245;48;5;236m"
	dockNoticeColor = "\x1b[0;1;38;5;16;48;5;78m"
	dockPrompt      = "> "
)

// dockLook draws the parts of the dock, without any color for a nil style
// (--noColor).
type dockLook struct{ style *interactiveStyle }

func (l dockLook) dim(text string) string { return l.style.hint(text) }

// bar returns the status bar, width columns wide: the state, the parts
// that fit, and at the right end the notice or, where there is room, the
// keys.
func (l dockLook) bar(status dockStatus, rate int, notice string, width int) string {
	color, dim, separator, noticeColor := dockBarColor, dockBarDimColor, " │ ", dockNoticeColor
	state := dockStates[status.state]
	head := state.color + " " + state.word + " " + color + " "
	if l.style == nil {
		color, dim, separator, noticeColor = "", "", " | ", ""
		head = "[" + state.word + "] "
	}
	parts := status.parts
	if rate > 0 && (status.state == dockLive || status.state == dockReady) {
		unit := "lines/s"
		if rate == 1 {
			unit = "line/s"
		}
		parts = append(parts[:len(parts):len(parts)], fmt.Sprintf("%d %s", rate, unit))
	}
	left := head + strings.Join(parts, dim+separator+color)
	right := dim + " " + status.keys + " "
	if notice != "" {
		notice = cutColumns(notice, width/2)
		right = noticeColor + " " + notice + " "
		left = cutColumns(left, width-textColumns(right)-1)
	}
	left = cutColumns(left, width-1)
	gap := width - textColumns(left) - textColumns(right)
	if gap < 1 {
		right, gap = "", width-textColumns(left)
	}
	return left + color + strings.Repeat(" ", gap) + right
}

// panelRow returns a row of the panel.
func (l dockLook) panelRow(text string) string {
	if l.style == nil {
		return "| " + text
	}
	return l.style.hint("│") + " " + text
}

// rule returns a line across the output with text in it.
func (l dockLook) rule(text string, width int) string {
	text = cutColumns("── "+text+" ", width)
	return l.style.hint(text + strings.Repeat("─", max(0, width-textColumns(text))))
}

// input returns the input row and the cursor's column in it: the part of
// the line around the cursor that fits, or the placeholder.
func (l dockLook) input(line dockLine, placeholder string, width int) (string, int) {
	prompt := l.style.paint(l.style.themeOf().Prompt, dockPrompt)
	start := len(dockPrompt) + 1
	room := width - len(dockPrompt) - 1
	if len(line.cells) == 0 {
		return prompt + l.dim(cutColumns(placeholder, room)), start
	}
	cursor := min(line.cursor, len(line.cells))
	from, columns := cursor, 0
	for from > 0 && columns+displayWidth(string(line.cells[from-1])) <= room {
		from--
		columns += displayWidth(string(line.cells[from]))
	}
	to, all := cursor, columns
	for to < len(line.cells) && all+displayWidth(string(line.cells[to])) <= room {
		all += displayWidth(string(line.cells[to]))
		to++
	}
	text := string(line.cells[from:to])
	if from == 0 && to == len(line.cells) {
		text = l.style.typedLine(text)
	}
	return prompt + text, start + columns
}

// typedLine paints the line being typed: the command, and a query as
// everywhere else.
func (s *interactiveStyle) typedLine(line string) string {
	if s == nil {
		return line
	}
	word, rest, found := strings.Cut(line, " ")
	switch {
	case !strings.HasPrefix(line, ":") && !strings.HasPrefix(line, "/"):
		return s.query(line)
	case !found || strings.HasPrefix(line, "/"):
		return s.paint(s.theme.Command, line)
	case word == queryCommand:
		rest = s.query(rest)
	}
	return s.paint(s.theme.Command, word) + " " + rest
}

// dockStatus returns the bar of the session. asking says that the host key
// question waits for its answer. It takes the locks of the client's state,
// so it is not called under the dock's.
func (c *baseClient) dockStatus(pause *interactivePause, asking bool) dockStatus {
	args, spec, connections := c.snapshotMutableState()
	status := dockStatus{keys: "Enter pauses  Tab completes  ? helps", placeholder: dockPlaceholder(args)}
	files := c.sessionFiles()
	nothing := namesNoFile(strings.Join(files, ","))
	switch {
	case asking:
		status.state, status.keys, status.placeholder = dockAsking, "Enter answers", "y, a, n or d"
	case isQueryBuilder(args):
		status.state, status.keys = dockBuilding, "Tab guides  Enter runs  ? helps"
	case pause.shown.Load():
		status.state, status.keys = dockPaused, "Enter goes on  Tab completes  ? helps"
	case nothing:
		status.state = dockIdle
	case args.Mode != omode.TailClient:
		// The files are read once, and what was read stays until the next
		// command.
		status.state = dockReady
	}
	active, _ := partitionReloadConnections(connections)
	switch {
	case args.Serverless:
		status.parts = append(status.parts, "local")
	case isQueryBuilder(args):
		status.parts = append(status.parts, countOf(len(connections), "server"))
	default:
		status.parts = append(status.parts, fmt.Sprintf("%d of %s", len(active), countOf(len(connections), "server")))
	}
	switch {
	case nothing:
		status.parts = append(status.parts, "no files yet, type :files PATH")
	case len(files) == 1:
		status.parts = append(status.parts, shortFile(files[0]))
	default:
		status.parts = append(status.parts, fmt.Sprintf("%s and %d more", shortFile(files[0]), len(files)-1))
	}
	if !isQueryBuilder(args) {
		status.parts = append(status.parts, cutColumns(workloadText(args, spec), 60))
	}
	return status
}

func countOf(n int, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return fmt.Sprintf("%d %ss", n, what)
}

// shortFile returns a path as it is, or its end if it is long.
func shortFile(file string) string {
	file = terminalLine(file)
	if textColumns(file) > 40 {
		return cutColumns("…/"+path.Base(file), 40)
	}
	return file
}

// workloadText says which lines a session shows, or its query.
func workloadText(args config.Args, spec SessionSpec) string {
	everything := spec.Regex == "" || spec.Regex == "."
	switch {
	case spec.Query != "":
		return terminalLine(spec.Query)
	case args.Mode != omode.TailClient && args.Mode != omode.GrepClient, everything && !spec.RegexInvert:
		return "every line"
	case everything:
		return "no line (--invert)"
	case spec.RegexInvert:
		return "not /" + terminalLine(spec.Regex) + "/"
	}
	return "/" + terminalLine(spec.Regex) + "/"
}
