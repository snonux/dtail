package clients

import (
	"fmt"
	"io"
	"os"
	"strings"
	"sync"

	"golang.org/x/term"

	"github.com/mimecast/dtail/internal/clients/clientlog"
	"github.com/mimecast/dtail/internal/mapr"
	"github.com/mimecast/dtail/internal/omode"
)

// liveLine is a line at the bottom of the output of a one-shot client that
// says how far the read is. It is written to stderr and never ends in a
// line break: the output that shares its terminal goes through Write, which
// takes the line off the screen first. The next tick draws it again.
type liveLine struct {
	mu     sync.Mutex
	tty    io.Writer
	output io.Writer // where Write writes to
	width  func() int
	shown  bool
	midRow bool // the output's last row has no line break yet
	ended  bool
	// prompting reports whether the host key question is being asked, which
	// owns the terminal then; asked is set once it was written.
	prompting func() bool
	asked     bool
}

const eraseRow = "\r\x1b[K"

// Write prints output in place of the line.
func (l *liveLine) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.write(p)
}

func (l *liveLine) write(p []byte) (int, error) {
	l.erase()
	if len(p) > 0 {
		l.midRow = p[len(p)-1] != '\n'
	}
	return l.output.Write(p)
}

// liveQuestion writes the host key question in place of the line. The
// question ends in the middle of a row, but the answer ends that row.
type liveQuestion struct{ line *liveLine }

func (q liveQuestion) Write(p []byte) (int, error) {
	q.line.mu.Lock()
	defer q.line.mu.Unlock()
	q.line.asked = true
	return q.line.write(p)
}

// draw shows text, cut to the terminal's width, unless the output is in the
// middle of a row or the host key question is asked.
func (l *liveLine) draw(text string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.prompting != nil && l.prompting() {
		l.erase()
		return
	}
	if l.asked {
		l.asked, l.midRow = false, false
	}
	if l.ended || l.midRow {
		return
	}
	// The last column stays free: some terminals wrap once it is written.
	_, _ = io.WriteString(l.tty, eraseRow+cutColumns(text, l.width()-1))
	l.shown = true
}

func (l *liveLine) erase() {
	if l.shown {
		_, _ = io.WriteString(l.tty, eraseRow)
		l.shown = false
	}
}

// clear takes the line off the screen, for good if end is set.
func (l *liveLine) clear(end bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.erase()
	l.ended = l.ended || end
}

// liveText is what the line says of the report: unlike a PROGRESS line
// (progressReport.line), which programs read, only what a person wants.
func (r progressReport) liveText() string {
	parts := []string{fmt.Sprintf("%s %3.0f%%  %s of %s", r.bar(), r.percent(), formatBytes(r.Bytes), formatBytes(r.Total))}
	if r.RateKnown && r.Rate > 0 {
		parts = append(parts, formatBytes(int64(r.Rate))+"/s")
		if left := r.eta(); left != "unknown" && left != "0s" {
			parts = append(parts, left+" left")
		}
	}
	if r.Servers > 1 {
		parts = append(parts, fmt.Sprintf("%d of %d servers", r.Reporting, r.Servers))
	}
	return strings.Join(parts, "  ")
}

// stderrIsTerminal reports whether stderr is a terminal that understands
// escape sequences.
func stderrIsTerminal() bool {
	name := os.Getenv("TERM")
	return name != "" && name != "dumb" && term.IsTerminal(int(os.Stderr.Fd()))
}

func stderrWidth() int {
	if width, _, err := term.GetSize(int(os.Stderr.Fd())); err == nil && width > 0 {
		return width
	}
	return 80
}

// wantsLiveProgress reports whether the client shows the live line: a
// one-shot dcat, dgrep or dmap run by a person. --plain, --quiet and
// Client.StatusBarDisable turn it off, and --progress asks for lines.
func (c *baseClient) wantsLiveProgress() bool {
	switch c.Mode {
	case omode.CatClient, omode.GrepClient, omode.MapClient:
	default:
		return false
	}
	if c.InteractiveQuery || c.QueryBuilder || c.Progress || c.Plain || c.Quiet {
		return false
	}
	return c.profile.liveProgress && c.runtime.clientCfg != nil && !c.runtime.clientCfg.StatusBarDisable &&
		stderrIsTerminal()
}

// startLiveProgress has the client's reads shown in a live line. The
// returned func takes it off the screen and gives the output back; it is
// called when the sessions ended, before a final result is printed.
func (c *baseClient) startLiveProgress() (end func()) {
	if !c.wantsLiveProgress() {
		return func() {}
	}
	line := &liveLine{tty: os.Stderr, output: os.Stdout, width: stderrWidth}
	asker, asks := c.hostKeyCallback.(interface {
		Prompting() bool
		SetPromptOutput(question, details io.Writer)
	})
	if asks {
		line.prompting = asker.Prompting
	}
	shared := sameTerminal(os.Stdout, os.Stderr)
	if shared {
		if asks {
			asker.SetPromptOutput(liveQuestion{line}, line)
		}
		clientlog.Redirect(c.clientLogger(), line)
		c.runtime.setTerminalOutput(line)
		c.stats.setInterruptOutput(line)
	}
	c.stats.live = func(report progressReport) {
		if report.Reporting > 0 && report.Bytes < report.Total {
			line.draw(report.liveText())
		} else {
			line.clear(false)
		}
	}
	return func() {
		line.clear(true)
		if shared {
			c.stats.setInterruptOutput(nil)
			c.runtime.setTerminalOutput(nil)
			clientlog.Redirect(c.clientLogger(), nil)
			if asks {
				asker.SetPromptOutput(nil, nil)
			}
		}
	}
}

// partialNote says, on a terminal, that a table of dmap is not the final
// one, as it looks the same: "" for a final one, one of a query that
// follows its files, or once everything was read.
func (c *MaprClient) partialNote(final bool) string {
	args, _ := c.snapshotConnectionState()
	if final || c.mode != DefaultMode || args.Mode != omode.MapClient || args.Plain || !stdoutIsTerminal() {
		return ""
	}
	totals := c.progressTotals()
	if totals.Reporting == 0 {
		if args.InteractiveQuery {
			// All may be read: the session stays open after it.
			return ""
		}
		return c.interactiveStyle().hint("(so far, still reading)")
	}
	if totals.Bytes >= totals.Total && totals.Reporting >= totals.Servers {
		return ""
	}
	return c.interactiveStyle().hint(fmt.Sprintf("(so far, %.0f%% read)", progressReport{progressTotals: totals}.percent()))
}

// explainEmptyResult says on stderr, to a person, why a one-shot dmap
// printed nothing: only once every file was read, else nothing is known about
// their lines (what went wrong was logged). A dtail --query is no such client:
// it follows its files, so its last interval may well be empty.
func (c *MaprClient) explainEmptyResult(query *mapr.Query) {
	if c.Mode != omode.MapClient || !c.readCompletely || !c.profile.liveProgress ||
		c.InteractiveQuery || c.Quiet || c.Plain || !stderrIsTerminal() {
		return
	}
	_, _ = fmt.Fprintln(os.Stderr, emptyResultText(query.Table, len(query.Where) > 0))
}

func emptyResultText(table string, filtered bool) string {
	reason := "no line of the files has fields to count"
	if table != "" {
		reason = "no line of the files belongs to table " + table
	}
	if filtered {
		reason += ", or none passed the where clause"
	}
	return "dmap: no result: " + reason + ".\n" +
		"dmap without --query opens the query builder: there :fields lists the tables and fields."
}
