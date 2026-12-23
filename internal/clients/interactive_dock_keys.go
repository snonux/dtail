package clients

import (
	"bytes"
	"io"
	"os"
	"time"

	"golang.org/x/term"

	"github.com/mimecast/dtail/internal/clients/clientlog"
	"github.com/mimecast/dtail/internal/config"
)

const (
	keyCtrlC = 0x03
	keyCtrlL = 0x0c
	keyCtrlQ = 0x11
	keyCtrlS = 0x13
	keyCtrlZ = 0x1a
)

// dockKeys reads the terminal of an editor with a dock and takes the keys
// that are not the line's. While a line is read, Ctrl-C, Ctrl-Z, Ctrl-S and
// Ctrl-Q reach dtail as keys (lineKeysMode); while a command runs they do
// what they do without a dock.
type dockKeys struct {
	*os.File
	e *interactiveEditor
}

func (k dockKeys) Read(p []byte) (int, error) {
	for {
		n, err := k.File.Read(p)
		if err != nil || k.e.keys.pasting {
			return n, err
		}
		if i := dockKeyIndex(k.e.keys.held, p[:n]); i >= 0 {
			// The keys typed ahead of it are the line's, the ones behind
			// a Ctrl-C go with the line it clears, but not a paste: its
			// end marker would come without its start.
			key := p[i]
			out := append([]byte(nil), p[:i]...)
			out = append(out, k.e.dockKey(key)...)
			rest := p[i+1 : n]
			if key == keyCtrlC {
				paste := bytes.Index(rest, pasteStart)
				if paste < 0 {
					paste = len(rest)
				}
				rest = rest[paste:]
			}
			out = append(out, rest...)
			if len(out) == 0 {
				continue
			}
			return copy(p, out), nil
		}
		if n == 1 && p[0] == escByte {
			k.e.dock.closePanel()
			if k.e.vi == nil {
				continue
			}
		}
		return n, nil
	}
}

// dockKeyIndex returns the index in read of the first key of dockKey, or -1.
// The control characters of a bracketed paste are text, which editInput makes
// blanks: a pasted Ctrl-C would else drop the paste's end marker, and the
// editor would take every later key as pasted. held is the start of a paste
// marker that editInput kept from the read before.
func dockKeyIndex(held, read []byte) int {
	if !bytes.ContainsAny(read, "\x03\x1a\x11\x13\x0c") {
		return -1
	}
	data := append(append([]byte(nil), held...), read...)
	pasting := false
	for i := 0; i < len(data); i++ {
		switch {
		case !pasting && bytes.HasPrefix(data[i:], pasteStart):
			pasting = true
			i += len(pasteStart) - 1
		case pasting && bytes.HasPrefix(data[i:], pasteEnd):
			pasting = false
			i += len(pasteEnd) - 1
		case pasting || i < len(held):
		case bytes.IndexByte([]byte{keyCtrlC, keyCtrlZ, keyCtrlQ, keyCtrlS, keyCtrlL}, data[i]) >= 0:
			return i - len(held)
		}
	}
	return -1
}

// clearLineKeys are the keys that clear the Terminal's line: to its end,
// then delete to its start.
var clearLineKeys = []byte("\x05\x15")

// dockKey does what key asks for and returns the keys the Terminal gets
// instead of it. It runs in the control loop's goroutine, which owns the
// pause.
func (e *interactiveEditor) dockKey(key byte) []byte {
	switch key {
	case keyCtrlC:
		if e.dock.typed() != "" {
			e.dock.closePanel()
			if e.vi != nil {
				e.vi.reset()
			}
			return clearLineKeys
		}
		// The statistics, and the end when pressed twice.
		_ = signalTerminalGroup(os.Interrupt)
	case keyCtrlZ:
		e.stopJob()
	case keyCtrlL:
		e.dock.repaint()
	case keyCtrlS:
		if !e.builder {
			e.pause.pause()
		}
	case keyCtrlQ:
		if !e.builder {
			e.pause.resume()
		}
	}
	e.refreshDock()
	return nil
}

// stopJob stops the job as Ctrl-Z does, with the terminal as dtail found
// it: the shell's prompt would else be drawn into the dock.
func (e *interactiveEditor) stopJob() {
	e.dock.suspend()
	e.editMu.Lock()
	_ = e.mode.restore()
	e.setPasteMode(false)
	e.editMu.Unlock()
	_ = stopTerminalGroup()
	// The stop may come a moment after the call returns, which must not
	// draw the dock before it. Then the job was continued, or it was not
	// stopped at all (no job control).
	time.Sleep(stopJobDelay)
	e.continueJob()
}

// stopJobDelay is the time a stop signal has to take effect.
const stopJobDelay = 50 * time.Millisecond

// continueJob takes the terminal back after a stop. A job continued in the
// background leaves it alone and prints its output plainly until it is in
// the foreground again.
func (e *interactiveEditor) continueJob() {
	e.editMu.Lock()
	defer e.editMu.Unlock()
	if e.editing || e.closed || !e.mode.foreground() {
		return
	}
	_ = e.mode.reapply()
	e.setPasteMode(true)
	e.dock.resume()
}

// lineKeysMode is a ttyMode that can pass the keys of dockKeys on.
type lineKeysMode interface {
	// passKeys sets (or, with false, ends) the mode in which Ctrl-C,
	// Ctrl-Z, Ctrl-S and Ctrl-Q are keys.
	passKeys(on bool) error
}

func (e *interactiveEditor) passKeys(on bool) {
	e.editMu.Lock()
	defer e.editMu.Unlock()
	if mode, ok := e.mode.(lineKeysMode); ok && !e.editing && !e.closed {
		_ = mode.passKeys(on)
	}
}

// refreshDock brings the bar up to date.
func (e *interactiveEditor) refreshDock() {
	if e.dock != nil {
		e.dock.refresh(e.dockStatus())
	}
}

// wantsDock reports whether the editor on tty gets a dock, and the size of
// the terminal: it must tell its size and be large enough, understand
// escape sequences, and be the one the output goes to. --plain and
// Client.StatusBarDisable keep the display without a dock.
func (c *baseClient) wantsDock(tty *os.File, ttyFd int, deps editorDeps) (width, height int, ok bool) {
	args, _ := c.snapshotConnectionState()
	if args.Plain || c.runtime == nil || c.runtime.clientCfg == nil || c.runtime.clientCfg.StatusBarDisable {
		return 0, 0, false
	}
	if name := deps.getenv("TERM"); name == "" || name == "dumb" {
		return 0, 0, false
	}
	width, height, err := term.GetSize(ttyFd)
	if err != nil || width < dockMinWidth || height < dockMinHeight || !deps.logOnTTY(tty) {
		return 0, 0, false
	}
	return width, height, true
}

// addDock gives the editor e, whose Terminal writes to the returned writer
// and reads through keys, a dock on tty.
func (c *baseClient) addDock(e *interactiveEditor, tty *os.File, keys *editInput,
	width, height int) dockLineWriter {

	e.dock = newDock(tty, dockLook{style: e.style}, width, height)
	keys.r = dockKeys{File: tty, e: e}
	e.dockStatus = func() dockStatus { return c.dockStatus(e.pause, e.answering()) }
	e.pause.docked = true
	return dockLineWriter{d: e.dock, onLine: func(line string) {
		if e.answering() {
			return
		}
		args, _ := c.snapshotConnectionState()
		e.dock.suggest(e.style.commandList(args, line))
	}}
}

// dockPlaceholder is what the empty input row says.
func dockPlaceholder(args config.Args) string {
	switch {
	case isQueryBuilder(args):
		return "from TABLE select FIELD, count(*) group by FIELD    (Tab says what comes next)"
	case hasTailCommand(args) || args.Mode.String() == "grep":
		return "/regex filters, : lists the commands"
	}
	return ": lists the commands"
}

// openDock draws the dock of e and sends everything there that goes to the
// terminal: the log with the retrieved lines, the output of the
// in-process server and the host key question. The returned func gives the
// terminal back, in the order that keeps later output off the dock's rows.
func (c *baseClient) openDock(e *interactiveEditor) (closeDock func()) {
	e.dock.open(e.dockStatus)
	clientlog.Redirect(c.clientLogger(), e.dock)
	c.runtime.setTerminalOutput(e.dock)
	asker, asks := c.hostKeyCallback.(interface {
		SetPromptOutput(question, details io.Writer)
	})
	if asks {
		asker.SetPromptOutput(dockQuestion{e.dock}, e.dock)
	}
	return func() {
		e.dock.close()
		if asks {
			asker.SetPromptOutput(nil, nil)
		}
		c.runtime.setTerminalOutput(nil)
		clientlog.Redirect(c.clientLogger(), nil)
	}
}

// dockQuestion shows the host key question in the panel until it is
// answered. The keys that "details" prints, too long for the panel, go to
// the output.
type dockQuestion struct{ d *dock }

func (q dockQuestion) Write(p []byte) (int, error) {
	q.d.show(string(p), 0)
	return len(p), nil
}
