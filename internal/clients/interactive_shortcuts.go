package clients

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"unicode"

	"github.com/mimecast/dtail/internal/config"
	"github.com/mimecast/dtail/internal/mapr"
	"github.com/mimecast/dtail/internal/omode"
)

// This file holds what a person may type at the terminal instead of a whole
// control command, the same in every interactive client and in dmap's query
// builder: /regex and / for the filter, ? and q, :files, a command by its
// first letters, and the answer to a line that is no command. Short forms
// are expanded here, in front of parseInteractiveCommand and
// parseBuilderCommand, so the parsers and with them the JSON control channel
// (docs/agents/control-json.md) know the full commands only.
const filesCommand = ":files"

var (
	// errFilterInQuery and errFilterInCat reject /regex in dmap and dcat.
	errFilterInQuery = errors.New("/regex filters lines, which a query does not print: " +
		`use where in the query, e.g. where $line contains "ERROR"`)
	errFilterInCat = errors.New("/regex is only available in dtail and dgrep (dcat prints every line)")
)

// controlWords are the words that, typed alone without their colon, are
// meant as a command (bareCommandHint, unknownCommandError).
var controlWords = map[string]string{
	"quit": ":quit", "exit": ":quit", "help": ":help", "show": ":show",
	"fields": ":fields", "probe": ":probe", "files": ":files PATH",
}

// parseTerminalLine parses a line typed at the terminal: its short form is
// expanded (expandControlLine), then parse, the parser of the control loop
// or of the query builder, reads it.
func parseTerminalLine(args config.Args, line string,
	parse func(config.Args, string) (interactiveCommand, error)) (interactiveCommand, error) {

	expanded, err := expandControlLine(args, line)
	switch {
	case err != nil:
		return interactiveCommand{}, err
	case expanded == filesCommand:
		return interactiveCommand{kind: "showfiles"}, nil
	}
	return parse(args, expanded)
}

// expandControlLine returns the control line that the short form line stands
// for, and line itself when it is none. In the query builder a line without
// a leading colon stays as it is, a query, except for the short forms, none
// of which can start one. A line that is no command is an error that says
// what to type instead (unknownCommandError).
func expandControlLine(args config.Args, line string) (string, error) {
	trimmed := strings.TrimSpace(line)
	switch trimmed {
	case "?":
		return ":help", nil
	case "q", ":q":
		return ":quit", nil
	}
	if pattern, ok := strings.CutPrefix(trimmed, "/"); ok {
		return expandFilter(args, pattern)
	}
	if !strings.HasPrefix(trimmed, ":") {
		if isQueryBuilder(args) {
			return line, nil
		}
		return "", unknownCommandError(args, trimmed)
	}
	word, rest := cutCommandWord(trimmed)
	command, err := resolveCommand(args, word)
	switch {
	case err != nil:
		return "", err
	case command == filesCommand && rest == "":
		return filesCommand, nil
	case command == filesCommand:
		return ":reload --files" + afterCommandWord(line), nil
	case command == word:
		return line, nil
	}
	return command + afterCommandWord(line), nil
}

// expandFilter returns the command that shows only the lines matching
// pattern, or every line without one: :tail in dtail, which also leaves a
// running query, a :reload in dgrep. Either ends an --invert in effect, so
// that /regex always means the lines that match.
func expandFilter(args config.Args, pattern string) (string, error) {
	pattern = strings.TrimSpace(pattern)
	switch {
	case hasTailCommand(args):
		if pattern == "" {
			pattern = "." // :tail alone means the regex followed before.
		}
		return tailCommand + " " + pattern, nil
	case args.Mode == omode.GrepClient:
		return ":reload --invert=false --regex " + quoteInteractiveArg(pattern), nil
	case args.Mode == omode.MapClient:
		return "", errFilterInQuery
	}
	return "", errFilterInCat
}

// cutCommandWord splits a trimmed control line into its first word and the
// rest without the blanks between them.
func cutCommandWord(trimmed string) (word, rest string) {
	if i := strings.IndexAny(trimmed, " \t"); i >= 0 {
		return trimmed[:i], strings.TrimLeft(trimmed[i:], " \t")
	}
	return trimmed, ""
}

// afterCommandWord returns what follows the first word of line as typed,
// from its blank on, as a :reload value may end in an escaped blank
// (parseInteractiveReload).
func afterCommandWord(line string) string {
	line = strings.TrimLeftFunc(line, unicode.IsSpace)
	if i := strings.IndexAny(line, " \t"); i >= 0 {
		return line[i:]
	}
	return ""
}

// terminalCommands returns the commands of the mode of args without the
// blank Tab adds, :files included.
func terminalCommands(args config.Args) []string {
	commands := []string{filesCommand}
	for _, command := range interactiveCommandsFor(args) {
		commands = append(commands, strings.TrimSpace(command))
	}
	return commands
}

// resolveCommand returns the command word names: itself when it is one of
// any mode (the parser says where a command of another mode exists), or the
// only command of this mode that starts with it.
func resolveCommand(args config.Args, word string) (string, error) {
	commands := terminalCommands(args)
	if slices.Contains(commands, word) || word == queryCommand || word == tailCommand {
		return word, nil
	}
	matches := matching(commands, word)
	switch {
	case len(matches) == 1:
		return matches[0], nil
	case len(matches) > 1 && word != ":":
		slices.Sort(matches)
		return "", fmt.Errorf("%s can be %s", word, strings.Join(matches, " or "))
	}
	return "", unknownCommandError(args, word)
}

// unknownCommandError says that text is no command and, where it can be
// told, what to type instead: the command a word without its colon or with
// a typo names, :query for a query, /regex for anything else without a
// colon in a client that filters lines.
func unknownCommandError(args config.Args, text string) error {
	unknown := fmt.Sprintf("unknown command %q", text)
	if command, ok := controlWords[strings.ToLower(strings.TrimPrefix(text, ":"))]; ok {
		return fmt.Errorf("%s: did you mean %s?", unknown, command)
	}
	if strings.HasPrefix(text, ":") {
		if command := closestCommand(terminalCommands(args), text); command != "" {
			return fmt.Errorf("%s: did you mean %s?", unknown, command)
		}
		return errors.New(unknown)
	}
	word, rest := cutCommandWord(text)
	switch {
	case rest != "" && hasQueryCommand(args) && slices.Contains(mapr.Keywords(), strings.ToLower(word)):
		return fmt.Errorf("%s: to run a query type :query in front of it", unknown)
	case hasTailCommand(args) || args.Mode == omode.GrepClient:
		return fmt.Errorf("%s: to see only the lines matching it type / in front of it", unknown)
	}
	return errors.New(unknown)
}

// maxCommandTypos is the largest edit distance at which a word is taken for
// a mistyped command.
const maxCommandTypos = 2

// closestCommand returns the command that word starts with or is at most
// maxCommandTypos edits away from, the closest first; "" for none.
func closestCommand(commands []string, word string) string {
	word = strings.ToLower(word)
	closest, distance := "", maxCommandTypos+1
	for _, command := range commands {
		if strings.HasPrefix(word, command) {
			return command
		}
		if d := editDistance(word, command); d < distance {
			closest, distance = command, d
		}
	}
	return closest
}

// editDistance returns how many bytes have to be inserted, deleted,
// replaced or swapped with their neighbor to turn a into b.
func editDistance(a, b string) int {
	rows := make([][]int, len(a)+1)
	for i := range rows {
		rows[i] = make([]int, len(b)+1)
		rows[i][0] = i
	}
	for j := range rows[0] {
		rows[0][j] = j
	}
	for i := 1; i <= len(a); i++ {
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			rows[i][j] = min(rows[i-1][j]+1, rows[i][j-1]+1, rows[i-1][j-1]+cost)
			if i > 1 && j > 1 && a[i-1] == b[j-2] && a[i-2] == b[j-1] {
				rows[i][j] = min(rows[i][j], rows[i-2][j-2]+1)
			}
		}
	}
	return rows[len(a)][len(b)]
}

// writeSessionFiles answers :files without a path: the files the session
// reads, or how to name some.
func (c *baseClient) writeSessionFiles(tty io.Writer) error {
	style := styleOf(tty)
	files := strings.Join(c.sessionFiles(), ",")
	if namesNoFile(files) {
		return writeControlLine(tty, style.hint("no files yet: type :files PATH to read some"))
	}
	return writeControlLine(tty, style.keyValues([]keyValue{{key: "files", value: files}}))
}

// completeTerminalLine is completeEditorLine for a line typed at the
// terminal, which may be a :files line: its paths complete as the value of
// the :reload --files it stands for, and :fil completes to the command. The
// JSON control channel, which has no :files, calls completeEditorLine.
func (c *baseClient) completeTerminalLine(pause *interactivePause, line string, pos int) completion {
	start := len(line) - len(strings.TrimLeft(line, " \t"))
	typed := line[start:max(pos, start)]
	if len(typed) > len(":fi") && strings.HasPrefix(filesCommand, typed) && pos == len(line) {
		completed := line[:start] + filesCommand + " "
		return completion{line: completed, pos: len(completed), changed: true}
	}
	const reload = ":reload --files"
	if rest, ok := strings.CutPrefix(typed, filesCommand); !ok || rest == "" || !strings.ContainsAny(rest[:1], " \t") {
		return c.completeEditorLine(pause, line, pos)
	}
	grown := len(reload) - len(filesCommand)
	result := c.completeEditorLine(pause, line[:start]+reload+line[start+len(filesCommand):], pos+grown)
	result.line = line[:start] + filesCommand + result.line[start+len(reload):]
	result.pos -= grown
	return result
}
