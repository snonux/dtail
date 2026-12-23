package clients

import (
	"strconv"
	"strings"
	"unicode/utf8"
)

// dockLine is the line the Terminal edits, put together from what it draws
// on a screen of one endless row: runes, a carriage return, and the cursor
// and erase sequences of golang.org/x/term.
type dockLine struct {
	cells  []rune
	cursor int
	esc    []rune // a sequence whose end has not been written yet
}

func (l *dockLine) feed(text string) {
	for _, r := range text {
		if len(l.esc) > 0 {
			l.escape(r)
			continue
		}
		switch r {
		case 0x1b:
			l.esc = append(l.esc, r)
		case '\n':
			l.cells, l.cursor = nil, 0
		case '\r':
			l.cursor = 0
		default:
			for len(l.cells) <= l.cursor {
				l.cells = append(l.cells, ' ')
			}
			l.cells[l.cursor] = r
			l.cursor++
		}
	}
	// The Terminal erases by writing blanks.
	for n := len(l.cells); n > l.cursor && l.cells[n-1] == ' '; n = len(l.cells) {
		l.cells = l.cells[:n-1]
	}
}

// escape takes the next rune of a sequence and applies the whole one.
func (l *dockLine) escape(r rune) {
	l.esc = append(l.esc, r)
	if len(l.esc) == 2 && r == '[' {
		return
	}
	if len(l.esc) > 2 && (r < '@' || r > '~') {
		return
	}
	n := 1
	if len(l.esc) > 3 {
		if parsed, err := strconv.Atoi(string(l.esc[2 : len(l.esc)-1])); err == nil {
			n = parsed
		}
	}
	switch r {
	case 'C':
		l.cursor += n
	case 'D':
		l.cursor = max(0, l.cursor-n)
	case 'K':
		l.cells = l.cells[:min(l.cursor, len(l.cells))]
	}
	l.esc = nil
}

// eachPart calls sequence for every escape sequence of s and char for every
// other rune, in order.
func eachPart(s string, sequence func(string), char func(rune)) {
	for i := 0; i < len(s); {
		if s[i] == escByte {
			end := sequenceEnd(s, i)
			sequence(s[i:end])
			i = end
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		char(r)
		i += size
	}
}

// sequenceEnd returns the end of the escape sequence of s that starts at i:
// a CSI sequence up to its final byte, an OSC one up to its terminator, any
// other ESC with the byte behind it.
func sequenceEnd(s string, i int) int {
	if i+1 >= len(s) {
		return len(s)
	}
	switch s[i+1] {
	case '[':
		for j := i + 2; j < len(s); j++ {
			if s[j] >= '@' && s[j] <= '~' {
				return j + 1
			}
		}
		return len(s)
	case ']':
		for j := i + 2; j < len(s); j++ {
			if s[j] == 0x07 {
				return j + 1
			}
			if s[j] == escByte {
				return min(j+2, len(s))
			}
		}
		return len(s)
	}
	_, size := utf8.DecodeRuneInString(s[i+1:])
	return i + 1 + size
}

// textColumns returns the columns of s without its escape sequences.
func textColumns(s string) int {
	if n, plain := plainColumns(s); plain {
		return n
	}
	n := 0
	eachPart(s, func(string) {}, func(r rune) { n += displayWidth(string(r)) })
	return n
}

// plainColumns returns the columns of s if it holds nothing but printable
// ASCII and colors, as nearly every output line does: the fast way through
// textColumns and sanitizeOutput.
func plainColumns(s string) (columns int, plain bool) {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x20 && s[i] < 0x7f {
			columns++
			continue
		}
		if s[i] != escByte || i+1 >= len(s) || s[i+1] != '[' {
			return 0, false
		}
		for i += 2; i < len(s) && (s[i] == ';' || (s[i] >= '0' && s[i] <= '9')); i++ {
		}
		if i >= len(s) || s[i] != 'm' {
			return 0, false
		}
	}
	return columns, true
}

// sanitizeOutput returns an output line that can neither leave its place
// nor be counted wrong: colors (SGR) stay, other sequences and control
// characters are dropped, and a tab becomes the blanks up to its stop.
func sanitizeOutput(line string) string {
	if _, plain := plainColumns(line); plain {
		return line
	}
	var sb strings.Builder
	sb.Grow(len(line))
	column := 0
	eachPart(line, func(sequence string) {
		if strings.HasPrefix(sequence, "\x1b[") && strings.HasSuffix(sequence, "m") {
			sb.WriteString(sequence)
		}
	}, func(r rune) {
		switch {
		case r == '\t':
			blanks := 8 - column%8
			sb.WriteString(strings.Repeat(" ", blanks))
			column += blanks
		case r < 0x20 || (r >= 0x7f && r < 0xa0):
		default:
			sb.WriteRune(r)
			column += displayWidth(string(r))
		}
	})
	return sb.String()
}

// cutColumns cuts s to width columns, with "…" where something is missing,
// and keeps its escape sequences.
func cutColumns(s string, width int) string {
	if textColumns(s) <= width {
		return s
	}
	var sb strings.Builder
	n, cut := 0, false
	eachPart(s, func(sequence string) {
		sb.WriteString(sequence)
	}, func(r rune) {
		columns := displayWidth(string(r))
		switch {
		case cut:
		case n+columns > width-1:
			cut = true
			sb.WriteRune('…')
		default:
			sb.WriteRune(r)
			n += columns
		}
	})
	return sb.String()
}

// wrapColumns breaks s at blanks into rows of at most width columns, each
// with the indentation of s. A word longer than a row is left as it is.
func wrapColumns(s string, width int) []string {
	if textColumns(s) <= width {
		return []string{s}
	}
	text := strings.TrimLeft(s, " ")
	indent := s[:len(s)-len(text)]
	var rows []string
	row := ""
	for i, word := range strings.Split(text, " ") {
		if i > 0 && textColumns(indent+row)+1+textColumns(word) > width {
			rows = append(rows, indent+row)
			row = openColors(row) + word
			continue
		}
		if i > 0 {
			row += " "
		}
		row += word
	}
	return append(rows, indent+row)
}

// openColors returns the color sequences of s behind its last reset, which
// the row after s goes on with.
func openColors(s string) string {
	open := ""
	eachPart(s, func(sequence string) {
		if sequence == "\x1b[0m" || sequence == "\x1b[m" {
			open = ""
			return
		}
		open += sequence
	}, func(rune) {})
	return open
}
