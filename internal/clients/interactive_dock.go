package clients

import (
	"fmt"
	"io"
	"strings"
	"sync"
	"time"
)

// The dock is the bottom of the terminal in an interactive session: a
// status bar that says what the session does and an input row that is
// always there. The output scrolls in a scroll region (DECSTBM) above them,
// so typing neither pauses it nor is overwritten by it. Answers, listings
// and help open in a panel between the output and the bar and close again,
// so they neither scroll away nor mix with the output.
//
// The rows from the top: the region (1 to bottom), of which the first used
// rows hold output, the panel, the bar, the input row. New output goes to
// the row below the used ones, or scrolls the region once it is full; as the
// region starts at the first row, terminals keep what scrolls off in their
// scrollback, as without a dock. A panel that opens scrolls the region up by
// the rows it needs and one that closes leaves them blank for the next
// output: nothing is drawn twice, so the scrollback holds every line once.
// Only a resize, Ctrl-L and the way back from another program (Ctrl-Z, the
// external editor) draw the newest lines again.
//
// Everything that reaches the terminal while the dock is open goes through
// it (baseClient.openDock), and every write to the terminal happens under
// mu, which is a leaf: nothing is called under it that takes another lock.
const (
	// dockMinWidth and dockMinHeight are the smallest terminal with a dock.
	dockMinWidth, dockMinHeight = 40, 10
	// dockRows are the rows of the bar and the input, dockMinOutput those
	// a panel leaves to the output.
	dockRows, dockMinOutput = 2, 3
	// dockEditorWidth is the width the Terminal is told, wider than any
	// line it takes (editorMaxLine), so that it never wraps one: dockLine
	// follows what it draws and the input row shows the part that fits.
	dockEditorWidth = 4 * editorMaxLine
	// dockKeepLines and dockKeepWidth bound the output kept to be drawn
	// again.
	dockKeepLines, dockKeepWidth = 200, 16 << 10
	// dockTick is how often the bar is brought up to date.
	dockTick = 250 * time.Millisecond
	// dockNoticeTime is how long a short answer stays.
	dockNoticeTime = 6 * time.Second
)

// dockPanel is the text between output and bar.
type dockPanel struct {
	rows []string
	// suggests is set for the command list shown while one is typed: it
	// makes room for anything else and follows the line.
	suggests bool
	// until is when the panel closes by itself; zero leaves it open until
	// the next line is entered or Esc is pressed.
	until time.Time
}

type dock struct {
	mu            sync.Mutex
	tty           io.Writer
	look          dockLook
	width, height int
	// drawing is false until open, while another program has the terminal
	// (suspend) and after close: output then goes to the terminal as it is.
	drawing bool
	closed  bool
	// bottom is the last row of the region, used the rows holding output.
	bottom, used int
	lines        []string // the newest output lines, sanitized
	tail         string   // output behind the last line break
	panel        dockPanel
	line         dockLine
	status       dockStatus
	notice       string
	noticeUntil  time.Time
	printed      int // lines since the last tick counted them
	rates        []int
	done         chan struct{}
	ticking      sync.WaitGroup
}

func newDock(tty io.Writer, look dockLook, width, height int) *dock {
	return &dock{tty: tty, look: look, width: width, height: height, done: make(chan struct{})}
}

// open takes the terminal: what is on the screen scrolls into the
// scrollback, and the dock is drawn. status is asked for the bar every
// dockTick, not under mu.
func (d *dock) open(status func() dockStatus) {
	first := status()
	d.mu.Lock()
	d.status = first
	d.drawing = true
	d.freshScreen()
	d.mu.Unlock()
	d.ticking.Add(1)
	go func() {
		defer d.ticking.Done()
		ticker := time.NewTicker(dockTick)
		defer ticker.Stop()
		for {
			select {
			case <-d.done:
				return
			case <-ticker.C:
				d.tick(status(), time.Now())
			}
		}
	}()
}

// tick brings the bar up to date and closes a panel whose time is over.
func (d *dock) tick(status dockStatus, now time.Time) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.status = status
	d.rates = append(d.rates, d.printed)
	d.printed = 0
	if over := len(d.rates) - int(2*time.Second/dockTick); over > 0 {
		d.rates = d.rates[over:]
	}
	if d.notice != "" && now.After(d.noticeUntil) {
		d.notice = ""
	}
	if !d.panel.until.IsZero() && now.After(d.panel.until) {
		d.replacePanel(dockPanel{})
		return
	}
	d.draw(d.barText())
}

// close gives the terminal back: the whole screen scrolls again and the
// cursor is below the output. Output written later goes to the terminal as
// it is. It is safe to call twice.
func (d *dock) close() {
	d.mu.Lock()
	if d.closed {
		d.mu.Unlock()
		return
	}
	d.closed = true
	close(d.done)
	d.leave()
	d.mu.Unlock()
	d.ticking.Wait()
}

// suspend leaves the terminal to another program until resume.
func (d *dock) suspend() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.leave()
}

// resume takes the terminal back after suspend and draws the newest lines
// again. It does nothing while the dock is drawn or closed.
func (d *dock) resume() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.drawing || d.closed {
		return
	}
	d.drawing = true
	d.freshScreen()
	d.redraw()
}

// leave ends drawing. The caller holds mu.
func (d *dock) leave() {
	if !d.drawing {
		return
	}
	if d.tail != "" {
		tail := d.tail
		d.tail = ""
		d.printLines([]string{tail})
	}
	row := d.used + 1
	d.panel = dockPanel{}
	d.write(fmt.Sprintf("\x1b[r\x1b[%d;1H\x1b[0m\x1b[J\x1b[?25h", min(row, d.height)))
	if row > d.height {
		d.write("\n")
	}
	d.drawing = false
}

// resetSequence ends the scroll region on a terminal that is left without
// close (interactiveEditor.restoreForForcedExit).
func (d *dock) resetSequence() string { return "\x1b[r\x1b[999;1H\x1b[0m\x1b[J" }

// freshScreen scrolls what is on the screen down to the cursor into the
// scrollback, not the empty rows below, and draws an empty region and the
// dock. The caller holds mu.
func (d *dock) freshScreen() {
	d.used = 0
	d.write("\x1b7\x1b[r\x1b8" + strings.Repeat("\n", d.height))
	d.layout()
}

// layout sets the region for the panel's rows and draws panel, bar and
// input. The caller holds mu.
func (d *dock) layout() {
	d.bottom = d.regionRows()
	d.used = min(d.used, d.bottom)
	d.write(fmt.Sprintf("\x1b[1;%dr", d.bottom))
	var sb strings.Builder
	for row := d.used + 1; row <= d.bottom; row++ {
		fmt.Fprintf(&sb, "\x1b[%d;1H\x1b[0m\x1b[2K", row)
	}
	for i, text := range d.panel.rows {
		fmt.Fprintf(&sb, "\x1b[%d;1H\x1b[0m\x1b[2K%s", d.bottom+1+i, d.look.panelRow(cutColumns(text, d.width-3)))
	}
	sb.WriteString(d.barText())
	d.draw(sb.String())
}

// regionRows is how many rows the panel leaves to the output.
func (d *dock) regionRows() int {
	return max(1, d.height-dockRows-len(d.panel.rows))
}

// redraw clears the region and draws the newest lines that fit. The caller
// holds mu.
func (d *dock) redraw() {
	if !d.drawing {
		return
	}
	// Not d.bottom, which is that of the size before a resize until layout.
	first, rows, bottom := len(d.lines), 0, d.regionRows()
	for first > 0 && rows+d.rowsOf(d.lines[first-1]) <= bottom {
		first--
		rows += d.rowsOf(d.lines[first])
	}
	kept := d.lines
	d.used = 0
	d.lines = nil
	d.layout()
	d.printLines(kept[first:])
	d.lines = kept
}

// resize takes over the size of the terminal, whose rows it may have
// wrapped anew: all is drawn again.
func (d *dock) resize(width, height int) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if width == d.width && height == d.height {
		return
	}
	d.width, d.height = max(width, 4), max(height, dockRows+1)
	if limit := d.panelLimit(); len(d.panel.rows) > limit {
		d.panel.rows = d.panel.rows[:limit]
	}
	d.clear()
}

// repaint draws everything again (Ctrl-L).
func (d *dock) repaint() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.clear()
}

// clear is repaint for a caller that holds mu.
func (d *dock) clear() {
	if d.drawing {
		d.write("\x1b[r\x1b[0m\x1b[2J")
		d.redraw()
	}
}

func (d *dock) write(s string) { _, _ = io.WriteString(d.tty, s) }

// draw writes text and puts the cursor into the input. The caller holds mu.
func (d *dock) draw(text string) {
	if d.drawing {
		d.write("\x1b[?25l" + text + d.inputText() + "\x1b[?25h")
	}
}

// Write prints output into the region: the log and the retrieved lines. A
// line without its end is kept until that comes.
func (d *dock) Write(p []byte) (int, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.drawing {
		return d.tty.Write(p)
	}
	text := d.tail + string(p)
	end := strings.LastIndexByte(text, '\n')
	d.tail = text[end+1:]
	if end < 0 {
		return len(p), nil
	}
	lines := strings.Split(text[:end], "\n")
	d.printed += len(lines)
	d.printLines(lines)
	return len(p), nil
}

// mark prints a rule into the output, where the workload of the session
// changed.
func (d *dock) mark(text string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.drawing {
		d.printLines([]string{d.look.rule(time.Now().Format("15:04:05")+" "+terminalText(text), d.width-1)})
	}
}

// printLines prints whole lines, leaving the cursor where it is. The caller
// holds mu.
func (d *dock) printLines(lines []string) {
	var sb strings.Builder
	sb.WriteString("\x1b7\x1b[?25l")
	for _, line := range lines {
		line = sanitizeOutput(line)
		if d.used < d.bottom {
			fmt.Fprintf(&sb, "\x1b[%d;1H", d.used+1)
		} else {
			fmt.Fprintf(&sb, "\x1b[%d;1H\n", d.bottom)
		}
		sb.WriteString(line)
		sb.WriteString("\x1b[0m")
		d.used = min(d.bottom, d.used+d.rowsOf(line))
		if len(line) > dockKeepWidth {
			line = strings.ToValidUTF8(line[:dockKeepWidth], "")
		}
		d.lines = append(d.lines, line)
	}
	if over := len(d.lines) - dockKeepLines; over > dockKeepLines {
		d.lines = append([]string(nil), d.lines[over:]...)
	}
	sb.WriteString("\x1b8\x1b[?25h")
	d.write(sb.String())
}

// rowsOf returns how many rows line takes. A wide character that does not
// fit into the last column goes to the next row as a whole.
func (d *dock) rowsOf(line string) int {
	if columns, plain := plainColumns(line); plain {
		return max(1, (columns+d.width-1)/d.width)
	}
	rows, column := 1, 0
	eachPart(line, func(string) {}, func(r rune) {
		columns := displayWidth(string(r))
		if column+columns > d.width {
			rows++
			column = 0
		}
		column += columns
	})
	return rows
}

// panelLimit is how many rows a panel may have: some are left to the output.
func (d *dock) panelLimit() int { return max(1, d.height-dockRows-dockMinOutput) }

// panelSize returns the columns and rows of a panel.
func (d *dock) panelSize() (columns, rows int) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.width - 3, d.panelLimit()
}

// show opens a panel with text, for the time period, or until the next line
// for 0. An empty text closes the panel.
func (d *dock) show(text string, period time.Duration) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.notice = ""
	panel := dockPanel{rows: d.panelRows(text)}
	if period > 0 {
		panel.until = time.Now().Add(period)
	}
	d.replacePanel(panel)
}

// add appends text to the panel, or opens one with it.
func (d *dock) add(text string, period time.Duration) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.notice = ""
	rows := d.panelRows(text)
	panel := dockPanel{rows: rows}
	if !d.panel.suggests && len(d.panel.rows) > 0 {
		all := append(append([]string(nil), d.panel.rows...), rows...)
		panel.rows = all[max(0, len(all)-d.panelLimit()):]
	}
	if period > 0 && (len(d.panel.rows) == 0 || d.panel.suggests || !d.panel.until.IsZero()) {
		panel.until = time.Now().Add(period)
	}
	d.replacePanel(panel)
}

// suggest shows text while a command is typed, unless a panel is open.
func (d *dock) suggest(text string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.panel.rows) > 0 && !d.panel.suggests {
		return
	}
	d.replacePanel(dockPanel{rows: d.panelRows(text), suggests: true})
}

// closePanel closes the panel and reports whether one was open that
// somebody asked for.
func (d *dock) closePanel() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	open := len(d.panel.rows) > 0 && !d.panel.suggests
	d.replacePanel(dockPanel{})
	return open
}

// panelRows wraps text to the panel's width and cuts it to its height.
func (d *dock) panelRows(text string) []string {
	text = strings.TrimRight(text, "\r\n")
	if text == "" {
		return nil
	}
	var rows []string
	for _, line := range strings.Split(text, "\n") {
		rows = append(rows, wrapColumns(sanitizeOutput(line), d.width-3)...)
	}
	if limit := d.panelLimit(); len(rows) > limit {
		more := len(rows) - limit + 1
		rows = append(rows[:limit-1:limit-1], d.look.dim(fmt.Sprintf("... %d more lines, a larger window shows them", more)))
	}
	return rows
}

// replacePanel shows panel instead of the current one. The caller holds mu.
func (d *dock) replacePanel(panel dockPanel) {
	if len(panel.rows) == 0 && len(d.panel.rows) == 0 {
		d.panel = panel
		return
	}
	before := d.bottom
	d.panel = panel
	if !d.drawing {
		return
	}
	bottom := max(1, d.height-dockRows-len(panel.rows))
	if bottom < before && d.used > bottom {
		// The region gives rows away: what is there scrolls up.
		d.write(fmt.Sprintf("\x1b[%d;1H\x1b[0m%s", before, strings.Repeat("\n", d.used-bottom)))
		d.used = bottom
	}
	d.layout()
}

// say shows text in the bar for dockNoticeTime.
func (d *dock) say(text string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.notice, d.noticeUntil = text, time.Now().Add(dockNoticeTime)
	d.draw(d.barText())
}

// refresh shows status at once, not at the next tick.
func (d *dock) refresh(status dockStatus) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.status = status
	d.draw(d.barText())
}

// barText returns the status bar with its position. The caller holds mu.
func (d *dock) barText() string {
	lines := 0
	for _, n := range d.rates {
		lines += n
	}
	seconds := float64(len(d.rates)) * dockTick.Seconds()
	rate := 0
	if seconds > 0 {
		rate = int(float64(lines)/seconds + 0.5)
	}
	return fmt.Sprintf("\x1b[%d;1H\x1b[0m%s\x1b[0m", d.height-1, d.look.bar(d.status, rate, d.notice, d.width))
}

// inputText returns the input row with the cursor's place in it.
func (d *dock) inputText() string {
	text, column := d.look.input(d.line, d.status.placeholder, d.width)
	return fmt.Sprintf("\x1b[%d;1H\x1b[0m\x1b[2K%s\x1b[0m\x1b[%d;%dH", d.height, text, d.height, column)
}

// typed returns the line being typed.
func (d *dock) typed() string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return string(d.line.cells)
}

// dockLineWriter takes what the Terminal draws (it is told a screen of one
// endless row) and shows it in the input row. onLine is called, not under
// the dock's lock, with the line whenever it may have changed.
type dockLineWriter struct {
	d      *dock
	onLine func(line string)
}

func (w dockLineWriter) Write(p []byte) (int, error) {
	w.d.mu.Lock()
	w.d.line.feed(string(p))
	line := string(w.d.line.cells)
	w.d.draw("")
	w.d.mu.Unlock()
	if w.onLine != nil {
		w.onLine(line)
	}
	return len(p), nil
}
