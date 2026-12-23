package logtime

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
)

// rangeSeparator separates the borders of a time range.
const rangeSeparator = ".."

// baseMargin is how far, in seconds, the lines of a log may be out of order.
const baseMargin = 60

// pointLayouts are the forms a border of a time range can have, with how many
// seconds it covers and whether it names a date.
var pointLayouts = []struct {
	layout  string
	seconds Civil
	dated   bool
}{
	{"15:04", secondsPerMinute, false},
	{"15:04:05", 1, false},
	{"2006-01-02", secondsPerDay, true},
	{"2006-01-02 15:04", secondsPerMinute, true},
	{"2006-01-02T15:04", secondsPerMinute, true},
	{"2006-01-02 15:04:05", 1, true},
	{"2006-01-02T15:04:05", 1, true},
	{"20060102-150405", 1, true},
}

// point is a border of a time range: the seconds from first to last. Without
// a date they count from midnight.
type point struct {
	first, last Civil
	dated       bool
	set         bool
}

func (p point) on(midnight Civil) point {
	if p.set && !p.dated {
		p.first += midnight
		p.last += midnight
		p.dated = true
	}
	return p
}

// Range is a time range as given with --time. The zero value selects
// everything. A border without a date is on the day the range is resolved.
type Range struct {
	text     string
	from, to point
}

// ParseRange parses TIME, FROM..TO, FROM.. or ..TO. Both borders belong to the
// range, each with all the time its form covers: 12:30 ends with 12:30:59. An
// end without a date is on the day of a start that has one.
func ParseRange(text string) (Range, error) {
	text = strings.TrimSpace(text)
	r := Range{text: text}
	from, to, isRange := strings.Cut(text, rangeSeparator)
	from, to = strings.TrimSpace(from), strings.TrimSpace(to)
	if from == "" && to == "" {
		return Range{}, errors.New("time range is empty: want TIME, FROM..TO, FROM.. or ..TO")
	}

	var err error
	if r.from, err = parsePoint(from); err != nil {
		return Range{}, err
	}
	if !isRange {
		r.to = r.from
		return r, nil
	}
	if r.to, err = parsePoint(to); err != nil {
		return Range{}, err
	}
	if !r.from.set || !r.to.set {
		return r, nil
	}
	if r.to.dated && !r.from.dated {
		return Range{}, fmt.Errorf("time range %q: the start needs a date, as the end has one", text)
	}
	if r.from.dated && !r.to.dated {
		r.to = r.to.on(r.from.first.midnight())
	}
	if r.to.last < r.from.first {
		return Range{}, fmt.Errorf("time range %q ends before it starts; "+
			"for a range over midnight give both dates, as in 2006-01-02 23:30..2006-01-03 00:30", text)
	}
	return r, nil
}

func parsePoint(text string) (point, error) {
	if text == "" {
		return point{}, nil
	}
	for _, form := range pointLayouts {
		// time.Parse also takes 9:30 and fractions of a second.
		if len(text) != len(form.layout) {
			continue
		}
		at, err := time.Parse(form.layout, text)
		if err != nil {
			continue
		}
		first := CivilOf(at)
		if !form.dated {
			first -= civil(0, 1, 1, 0, 0, 0)
		}
		return point{first: first, last: first + form.seconds - 1, dated: form.dated, set: true}, nil
	}
	return point{}, fmt.Errorf("unknown time %q: want HH:MM[:SS], YYYY-MM-DD or YYYY-MM-DD HH:MM[:SS]", text)
}

// IsZero reports whether the range selects everything.
func (r Range) IsZero() bool { return r.text == "" }

// String returns the text the range was parsed from.
func (r Range) String() string { return r.text }

// Window is a time range with dates.
type Window struct {
	// From and To are the first and the last second of the window.
	From, To Civil
	// Margin is how many seconds the lines of a log may be out of order.
	Margin Civil
}

// Resolve returns the window of the range on the day of now. The margin covers
// an hour that is repeated in the time zone of now (the end of daylight saving
// time) when it is near the window.
func (r Range) Resolve(now time.Time) Window {
	today := CivilOf(now).midnight()
	window := Window{From: math.MinInt64 / 2, To: math.MaxInt64 / 2, Margin: baseMargin}
	if from := r.from.on(today); from.set {
		window.From = from.first
		window.Margin = max(window.Margin, baseMargin+repeatedTime(from.first, now.Location()))
	}
	if to := r.to.on(today); to.set {
		window.To = to.last
		window.Margin = max(window.Margin, baseMargin+repeatedTime(to.last, now.Location()))
	}
	return window
}

// repeatedTime returns by how many seconds the clocks of location are set back
// within three hours of at.
func repeatedTime(at Civil, location *time.Location) Civil {
	const around = 3 * 3600
	year, month, day := at.date()
	second := int(at - at.midnight())
	local := time.Date(year, time.Month(month), day, 0, 0, second, 0, location)
	_, before := local.Add(-around * time.Second).Zone()
	_, after := local.Add(around * time.Second).Zone()
	return Civil(max(before-after, 0))
}

// Contains reports whether at is in the window.
func (w Window) Contains(at Civil) bool { return at >= w.From && at <= w.To }

// HasFrom reports whether the window has a start.
func (w Window) HasFrom() bool { return w.From != math.MinInt64/2 }

// HasTo reports whether the window has an end.
func (w Window) HasTo() bool { return w.To != math.MaxInt64/2 }
