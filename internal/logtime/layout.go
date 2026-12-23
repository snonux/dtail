package logtime

import (
	"errors"
	"fmt"
	"strings"
)

// maxSearchLength is how far into a line, in bytes, its timestamp may start.
const maxSearchLength = 256

// maxLeadingLength is how many bytes, such as a bracket, may precede a
// timestamp that starts its line.
const maxLeadingLength = 1

// yearTolerance is how far after its reference time a timestamp without a
// year may lie before it is taken to be of the year before. It covers clock
// and time zone differences.
const yearTolerance = secondsPerDay

type elementKind uint8

const (
	literalElement elementKind = iota
	yearElement
	monthElement
	monthNameElement
	dayElement
	paddedDayElement
	hourElement
	minuteElement
	secondElement
	weekdayElement
)

// element is one part of a layout.
type element struct {
	kind    elementKind
	literal byte
}

// Layout is a compiled timestamp format.
type Layout struct {
	name     string
	elements []element
	length   int
	hasYear  bool
}

// layoutElements maps the parts of a format, which are those of the reference
// time of package time, to elements. A longer name comes before its prefixes.
var layoutElements = []struct {
	name string
	kind elementKind
}{
	{"2006", yearElement},
	{"Jan", monthNameElement},
	{"Mon", weekdayElement},
	{"01", monthElement},
	{"02", dayElement},
	{"_2", paddedDayElement},
	{"15", hourElement},
	{"04", minuteElement},
	{"05", secondElement},
}

// builtinLayouts are the formats every file is checked for.
var builtinLayouts = mustParseLayouts(
	"2006-01-02T15:04:05",  // ISO 8601, RFC 3339
	"2006-01-02 15:04:05",  // the same with a blank, e.g. log4j, Python
	"20060102-150405",      // DTail
	"0102-150405",          // DTail's own log lines
	"02/Jan/2006:15:04:05", // Apache and nginx access logs
	"2006/01/02 15:04:05",  // nginx error log, Go's log package
	"Jan _2 15:04:05",      // syslog
)

func mustParseLayouts(formats ...string) []Layout {
	layouts, err := ParseLayouts(formats)
	if err != nil {
		panic(err)
	}
	return layouts
}

// ParseLayouts compiles formats, see ParseLayout.
func ParseLayouts(formats []string) ([]Layout, error) {
	layouts := make([]Layout, 0, len(formats))
	for _, format := range formats {
		layout, err := ParseLayout(format)
		if err != nil {
			return nil, err
		}
		layouts = append(layouts, layout)
	}
	return layouts, nil
}

// ParseLayout compiles a timestamp format in the notation of Go's time
// package, made of 2006, 01 or Jan, 02 or _2, 15, 04, 05 and Mon. What follows
// the seconds in a line, such as a fraction or a time zone, is not part of the
// format. It needs at least a month, a day, an hour and a minute.
func ParseLayout(format string) (Layout, error) {
	layout := Layout{name: format, length: len(format)}
	seen := make(map[elementKind]bool)
	for rest := format; rest != ""; {
		next, length, err := nextElement(rest)
		if err != nil {
			return Layout{}, fmt.Errorf("timestamp format %q: %w", format, err)
		}
		if next.kind != literalElement && seen[next.kind] {
			return Layout{}, fmt.Errorf("timestamp format %q: %q is there twice", format, rest[:length])
		}
		seen[next.kind] = true
		layout.elements = append(layout.elements, next)
		rest = rest[length:]
	}

	switch {
	case seen[monthElement] == seen[monthNameElement]:
		return Layout{}, fmt.Errorf("timestamp format %q: needs one month, 01 or Jan", format)
	case seen[dayElement] == seen[paddedDayElement]:
		return Layout{}, fmt.Errorf("timestamp format %q: needs one day, 02 or _2", format)
	case !seen[hourElement] || !seen[minuteElement]:
		return Layout{}, fmt.Errorf("timestamp format %q: needs an hour, 15, and a minute, 04", format)
	case layout.elements[0].kind == literalElement:
		return Layout{}, fmt.Errorf("timestamp format %q: must start with a part of the time", format)
	}
	layout.hasYear = seen[yearElement]
	return layout, nil
}

func nextElement(format string) (next element, length int, err error) {
	for _, known := range layoutElements {
		if strings.HasPrefix(format, known.name) {
			return element{kind: known.kind}, len(known.name), nil
		}
	}
	c := format[0]
	switch {
	case isDigit(c):
		return element{}, 0, fmt.Errorf("unknown number at %q", format)
	case isLetter(c) && c != 'T':
		return element{}, 0, fmt.Errorf("unknown word at %q", format)
	case c == '\n':
		return element{}, 0, errors.New("must be a single line")
	}
	return element{literal: c}, 1, nil
}

// String returns the format the layout was compiled from.
func (l *Layout) String() string { return l.name }

// reference is the time a log was last written, which tells the year of
// timestamps without one.
type reference struct {
	at   Civil
	year int
}

func newReference(at Civil) reference {
	year, _, _ := at.date()
	return reference{at: at, year: year}
}

// find returns the first timestamp in line, and where it starts, that starts
// at the beginning of a word and within limit bytes. A time without a year is
// taken to be of the last twelve months before ref.
func (l *Layout) find(line []byte, limit int, ref *reference) (at Civil, start int, ok bool) {
	last := min(len(line)-l.length, limit)
	for ; start <= last; start++ {
		if start > 0 && isWord(line[start-1]) {
			continue
		}
		if end := start + l.length; end < len(line) && isDigit(line[end]) {
			continue
		}
		if at, ok = l.parse(line[start:start+l.length], ref); ok {
			return at, start, true
		}
	}
	return 0, 0, false
}

// parse reads text, which is as long as the layout.
func (l *Layout) parse(text []byte, ref *reference) (Civil, bool) {
	var year, month, day, hour, minute, second int
	ok := true
	for i := range l.elements {
		switch l.elements[i].kind {
		case literalElement:
			ok = text[0] == l.elements[i].literal
			text = text[1:]
		case yearElement:
			var century int
			if century, ok = twoDigits(text); ok {
				year, ok = twoDigits(text[2:])
				year += 100 * century
			}
			text = text[4:]
		case monthElement:
			month, ok = twoDigits(text)
			ok = ok && month >= 1 && month <= 12
			text = text[2:]
		case monthNameElement:
			month, ok = monthByName(text)
			text = text[3:]
		case dayElement:
			day, ok = twoDigits(text)
			ok = ok && day >= 1 && day <= 31
			text = text[2:]
		case paddedDayElement:
			day, ok = paddedDay(text)
			text = text[2:]
		case hourElement:
			hour, ok = twoDigits(text)
			ok = ok && hour <= 23
			text = text[2:]
		case minuteElement:
			minute, ok = twoDigits(text)
			ok = ok && minute <= 59
			text = text[2:]
		case secondElement:
			// 60 is a leap second.
			second, ok = twoDigits(text)
			ok = ok && second <= 60
			text = text[2:]
		case weekdayElement:
			ok = isLetter(text[0]) && isLetter(text[1]) && isLetter(text[2])
			text = text[3:]
		}
		if !ok {
			return 0, false
		}
	}
	if l.hasYear {
		return civil(year, month, day, hour, minute, second), true
	}
	// Around New Year, the year of the tolerance's end may be the next one.
	for _, candidate := range [...]int{ref.year + 1, ref.year} {
		if at := civil(candidate, month, day, hour, minute, second); at <= ref.at+yearTolerance {
			return at, true
		}
	}
	return civil(ref.year-1, month, day, hour, minute, second), true
}

func twoDigits(text []byte) (int, bool) {
	tens, ones := text[0]-'0', text[1]-'0'
	return int(tens)*10 + int(ones), tens <= 9 && ones <= 9
}

// paddedDay reads a day padded with a blank or a zero.
func paddedDay(text []byte) (int, bool) {
	if text[0] == ' ' {
		day := text[1] - '0'
		return int(day), day >= 1 && day <= 9
	}
	day, ok := twoDigits(text)
	return day, ok && day >= 1 && day <= 31
}

func monthByName(text []byte) (int, bool) {
	const names = "JanFebMarAprMayJunJulAugSepOctNovDec"
	for month := range 12 {
		if name := names[3*month:]; text[0] == name[0] && text[1] == name[1] && text[2] == name[2] {
			return month + 1, true
		}
	}
	return 0, false
}

func isDigit(c byte) bool  { return c >= '0' && c <= '9' }
func isLetter(c byte) bool { return c|0x20 >= 'a' && c|0x20 <= 'z' }
func isWord(c byte) bool   { return isDigit(c) || isLetter(c) }
