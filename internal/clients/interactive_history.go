package clients

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"github.com/mimecast/dtail/internal/config"
)

// The history file holds the lines entered in the line editor of any
// interactive client and of dmap's query builder, one per line, the latest
// at the end. It is cut to historyFileKeep lines once it exceeds
// historyFileMax bytes.
const (
	historyFileMax  = 256 << 10
	historyFileKeep = 1000
)

// editorHistory returns the lines a new line editor starts its history
// with, most recent first: those entered earlier in this process
// (seedHistory), else those of the history file.
func (c *baseClient) editorHistory() []string {
	if lines := c.seedHistory(); len(lines) > 0 {
		return lines
	}
	args, _ := c.snapshotConnectionState()
	return loadHistory(args)
}

// loadHistory returns the latest lines of the history file that mean
// something to the client of args, most recent first. A query of the
// builder is recalled as :query elsewhere, and the other way round; lines
// this client rejects (a typo, a command of another client) are left out.
func loadHistory(args config.Args) []string {
	if args.HistoryFile == "" {
		return nil
	}
	data, err := os.ReadFile(args.HistoryFile)
	if err != nil {
		return nil // No history yet, or none that can be read.
	}
	parse := parseInteractiveCommand
	if isQueryBuilder(args) {
		parse = parseBuilderCommand
	}
	var entries []string
	for _, line := range slices.Backward(strings.Split(string(data), "\n")) {
		line = historyLineFor(args, line)
		if line == "" || slices.Contains(entries, line) {
			continue
		}
		if _, err := parseTerminalLine(args, line, parse); err != nil {
			continue
		}
		if entries = append(entries, line); len(entries) == controlHistoryMax {
			break
		}
	}
	return entries
}

// historyLineFor returns line as the client of args takes it: a query is
// entered as it is in the query builder and with :query elsewhere.
func historyLineFor(args config.Args, line string) string {
	line = strings.TrimSpace(line)
	if isQueryBuilder(args) {
		if query, ok := strings.CutPrefix(line, queryCommand+" "); ok {
			return strings.TrimSpace(query)
		}
		return line
	}
	if len(line) >= 5 && strings.EqualFold(line[:5], "from ") ||
		len(line) >= 7 && strings.EqualFold(line[:7], "select ") {
		return queryCommand + " " + line
	}
	return line
}

// saveHistory appends line to the history file at path, which only the
// user can read as queries and patterns may hold private data. The history
// is a convenience: a file that cannot be written is no error.
func saveHistory(path, line string) {
	if path == "" || strings.ContainsFunc(line, unicode.IsControl) {
		return
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return
	}
	file, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	_, _ = file.WriteString(line + "\n")
	info, err := file.Stat()
	_ = file.Close()
	if err == nil && info.Mode().IsRegular() && info.Size() > historyFileMax {
		cutHistory(path)
	}
}

// cutHistory keeps the latest historyFileKeep lines of the history file, or
// those of half its largest size if they are long. Another client reads the
// old or the new file, never a part of one.
func cutHistory(path string) {
	data, err := os.ReadFile(path)
	if err != nil {
		return
	}
	lines := strings.SplitAfter(string(data), "\n")
	first, size := len(lines), 0
	for first > 0 && len(lines)-first <= historyFileKeep && size+len(lines[first-1]) <= historyFileMax/2 {
		first--
		size += len(lines[first])
	}
	temp, err := os.CreateTemp(filepath.Dir(path), "history-*.tmp")
	if err != nil {
		return
	}
	_, err = temp.WriteString(strings.Join(lines[first:], ""))
	if closeErr := temp.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		err = os.Rename(temp.Name(), path)
	}
	if err != nil {
		_ = os.Remove(temp.Name())
	}
}
