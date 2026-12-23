package cli

import (
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"golang.org/x/term"

	"github.com/mimecast/dtail/internal/config"
)

// argumentHints returns what a call of the client name is likely missing.
// They are hints only: the client runs as it always did, with the same
// output and exit status. set reports whether a flag was given, positional
// are the arguments behind the flags, and stdinHasData whether something
// may be read from stdin. onTerminal is set when a person reads them: a
// call that works as it is gets its hint only then.
func argumentHints(name string, args config.Args, set func(string) bool, positional []string,
	stdinHasData, onTerminal bool) []string {

	switch {
	case args.InteractiveQuery, !slices.Contains([]string{"dtail", "dcat", "dgrep", "dmap"}, name):
		return nil
	case name == "dmap" && args.QueryStr == "":
		// The query builder, which has hints of its own, or an error.
		return nil
	}
	if args.What == "" {
		if args.Serverless && stdinHasData {
			return nil
		}
		return []string{name + ": no files given, name them with --files PATH"}
	}
	if name != "dgrep" || set("grep") || set("regex") || !onTerminal || args.Quiet || args.Plain {
		return nil
	}
	if !set("files") && len(positional) > 1 {
		return []string{fmt.Sprintf("dgrep: no --grep REGEX given, so %q is read as a file: write --grep %s for the pattern",
			positional[0], shellQuoted(positional[0]))}
	}
	return []string{"dgrep: no --grep REGEX given, every line is printed"}
}

// shellQuoted returns word as it can be typed at a shell.
func shellQuoted(word string) string {
	if word != "" && strings.Trim(word, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_-./:=,") == "" {
		return word
	}
	return "'" + strings.ReplaceAll(word, "'", `'\''`) + "'"
}

func (r *ClientRunner) writeArgumentHints(name string, w io.Writer) {
	set := func(flag string) bool { return FlagWasSet(r.fs, flag) }
	for _, hint := range argumentHints(name, *r.args, set, r.fs.Args(), stdinHasData(), isTerminalWriter(w)) {
		_, _ = fmt.Fprintln(w, hint)
	}
}

// stdinHasData reports whether stdin is a pipe or a file.
func stdinHasData() bool {
	info, err := os.Stdin.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice == 0
}

func isTerminalWriter(w io.Writer) bool {
	file, ok := w.(*os.File)
	return ok && term.IsTerminal(int(file.Fd()))
}
