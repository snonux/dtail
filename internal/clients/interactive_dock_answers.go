package clients

import (
	"fmt"
	"strings"

	"github.com/mimecast/dtail/internal/config"
	"github.com/mimecast/dtail/internal/omode"
)

// dockAnswers is the control output of a session with a dock: what a
// command answers goes to the panel, and a short answer to the bar.
type dockAnswers struct {
	d      *dock
	styled *interactiveStyle
}

func (a dockAnswers) style() *interactiveStyle { return a.styled }

func (a dockAnswers) Write(p []byte) (int, error) {
	text := strings.TrimRight(string(p), "\r\n")
	columns, _ := a.d.panelSize()
	lines := strings.Count(text, "\n") + 1
	switch {
	case strings.TrimSpace(text) == "":
	case lines == 1 && textColumns(text) <= min(columns/2, 40) && !a.failed(text):
		plain := strings.Builder{}
		eachPart(text, func(string) {}, func(r rune) { plain.WriteRune(r) })
		a.d.say(plain.String())
	case lines <= 3:
		a.d.add(text, dockNoticeTime)
	default:
		a.d.add(text, 0)
	}
	return len(p), nil
}

// failed reports whether text is painted as an error, which belongs in the
// panel however short it is.
func (a dockAnswers) failed(text string) bool {
	return a.styled != nil && strings.HasPrefix(text, string(a.styled.theme.Error.Fg)+string(a.styled.theme.Error.Attr)) &&
		a.styled.theme.Error != a.styled.theme.Success
}

// commandHelp describes the commands, the same words in the list shown
// while one is typed and in the help of a session with a dock.
var commandHelp = []struct{ name, text string }{
	{"/regex", "only the lines matching regex; / alone shows every line again"},
	{queryCommand, "run a MapReduce query on the lines, e.g. :query from STATS select count($line)"},
	{tailCommand, "back to following lines, with another regex if you name one"},
	{filesCommand, "read other files (Tab lists remote paths)"},
	{":fields", "tables and fields found in the files; with a table its sample values"},
	{":show", "the settings of the session"},
	{":reload", "change several settings at once: --grep, --before, --after, --files, ..."},
	{":probe", "look for tables and fields again"},
	{":help", "keys and commands, ? for short"},
	{":quit", "end the session, q for short"},
}

// commandRows returns the described commands of the mode of args that
// start with typed, a row each.
func (s *interactiveStyle) commandRows(args config.Args, typed string) []string {
	available := terminalCommands(args)
	var rows []string
	for _, command := range commandHelp {
		if command.name == "/regex" {
			if !hasTailCommand(args) && args.Mode != omode.GrepClient {
				continue
			}
		} else if !strings.Contains(strings.Join(available, " ")+" ", command.name+" ") {
			continue
		}
		if strings.HasPrefix(command.name, typed) {
			rows = append(rows, s.describedRow(command.name, command.text))
		}
	}
	return rows
}

// describedRow returns a name with what it is, the texts in one column.
func (s *interactiveStyle) describedRow(name, text string) string {
	gap := strings.Repeat(" ", max(1, 12-textColumns(name)))
	return s.paint(s.themeOf().Command, name) + gap + text
}

// commandList is the panel shown while line, a command, is typed.
func (s *interactiveStyle) commandList(args config.Args, line string) string {
	if !strings.HasPrefix(line, ":") || strings.ContainsAny(line, " \t") {
		return ""
	}
	rows := s.commandRows(args, line)
	if len(rows) > 1 && line == ":q" {
		// ":q" quits, although more commands start with it.
		rows = append(s.commandRows(args, ":quit"), rows[:len(rows)-1]...)
	}
	return strings.Join(rows, "\n")
}

// dockHelp is :help in a session with a dock.
func (s *interactiveStyle) dockHelp(args config.Args) string {
	enter, line := "pauses the output, or lets it go on (on an empty line)", "the line"
	if isQueryBuilder(args) {
		enter, line = "runs the query", "the query"
	}
	rows := []string{s.paint(s.themeOf().Heading, "Keys"),
		s.describedRow("Enter", enter),
		s.describedRow("Tab", "completes commands, flags, remote paths and queries"),
		s.describedRow("Up, Down", "earlier lines"),
		s.describedRow("Alt-E", "edits "+line+" in $EDITOR"),
		s.describedRow("Ctrl-C", "clears the line; on an empty one statistics, twice quits"),
		s.describedRow("Ctrl-L", "draws the screen again"),
		s.describedRow("Esc", "closes this panel"),
		s.paint(s.themeOf().Heading, "Commands (their first letters do)")}
	if isQueryBuilder(args) {
		rows = append(rows, s.describedRow("from ...", "the query, e.g. from STATS select count($line) group by $hostname"))
	}
	return strings.Join(append(rows, s.commandRows(args, "")...), "\n")
}

// writeDockState is :show in a session with a dock.
func (c *baseClient) dockSettings(s *interactiveStyle) string {
	args, spec, connections := c.snapshotMutableState()
	active, _ := partitionReloadConnections(connections)
	servers := fmt.Sprintf("%d of %d connected", len(active), len(connections))
	if args.Serverless {
		servers = "none, local files"
	}
	files := terminalLine(strings.Join(c.sessionFiles(), ", "))
	if namesNoFile(files) {
		files = "none yet, type :files PATH"
	}
	output := "with server and file in front of every line"
	if args.Quiet {
		output += ", without messages of the client (--quiet)"
	}
	rows := [][2]string{{"servers", servers}, {"files", files}}
	switch {
	case isQueryBuilder(args):
		rows = append(rows, [2]string{"query", "none yet, type it and press Enter"})
	case spec.Query != "":
		rows = append(rows, [2]string{"query", s.query(terminalLine(spec.Query))})
	default:
		rows = append(rows, [2]string{"lines", workloadText(args, spec)})
		if args.BeforeContext > 0 || args.AfterContext > 0 {
			rows = append(rows, [2]string{"context", fmt.Sprintf("%d lines before, %d after", args.BeforeContext, args.AfterContext)})
		}
		if args.MaxCount > 0 {
			rows = append(rows, [2]string{"stops after", fmt.Sprintf("%d matches per file", args.MaxCount)})
		}
	}
	if !args.TimeRange.IsZero() {
		rows = append(rows, [2]string{"time", args.TimeRange.String()})
	}
	if spec.Timeout > 0 {
		rows = append(rows, [2]string{"timeout", fmt.Sprintf("%d seconds", spec.Timeout)})
	}
	rows = append(rows, [2]string{"output", output})
	text := make([]string, len(rows))
	for i, row := range rows {
		text[i] = s.describedRow(row[0], row[1])
	}
	return strings.Join(text, "\n")
}
