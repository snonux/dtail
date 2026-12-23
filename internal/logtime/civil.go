package logtime

import "time"

const (
	secondsPerMinute = 60
	secondsPerDay    = 24 * 60 * secondsPerMinute
)

// Civil is a wall clock time in seconds since 1970-01-01 00:00:00 of the same,
// unspecified time zone. Two Civil times are only comparable when they were
// written in the same zone.
type Civil int64

// CivilOf returns the wall clock time of t in its location.
func CivilOf(t time.Time) Civil {
	year, month, day := t.Date()
	hour, minute, second := t.Clock()
	return civil(year, int(month), day, hour, minute, second)
}

// civil returns the time of the given date and time. A day past the end of
// its month (29 February of a year without one) continues in the next month.
func civil(year, month, day, hour, minute, second int) Civil {
	return Civil(int64(daysSinceEpoch(year, month, day))*secondsPerDay +
		int64(hour*3600+minute*60+second))
}

// daysSinceEpoch returns the days from 1970-01-01 to a date of the Gregorian
// calendar. The year is taken to start in March, so that a leap day is its
// last day. time.Date gives the same, but is much slower, and this runs for
// every line.
func daysSinceEpoch(year, month, day int) int {
	if month <= 2 {
		year--
		month += 12
	}
	// 719468 is the number of days from 0000-03-01 to 1970-01-01.
	return 365*year + floorDiv(year, 4) - floorDiv(year, 100) + floorDiv(year, 400) +
		(153*(month-3)+2)/5 + day - 1 - 719468
}

func floorDiv(a, b int) int {
	if a < 0 {
		return -((-a + b - 1) / b)
	}
	return a / b
}

// date returns the calendar date of c.
func (c Civil) date() (year, month, day int) {
	y, m, d := time.Unix(int64(c), 0).UTC().Date()
	return y, int(m), d
}

// midnight returns the start of the day of c.
func (c Civil) midnight() Civil {
	year, month, day := c.date()
	return civil(year, month, day, 0, 0, 0)
}

// String returns c as "2006-01-02 15:04:05".
func (c Civil) String() string {
	return time.Unix(int64(c), 0).UTC().Format(time.DateTime)
}
