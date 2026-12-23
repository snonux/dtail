package logtime

import (
	"math/rand"
	"strings"
	"testing"
	"time"
)

func mustRange(t *testing.T, text string) Range {
	t.Helper()
	r, err := ParseRange(text)
	if err != nil {
		t.Fatalf("ParseRange(%q): %v", text, err)
	}
	return r
}

func at(t *testing.T, text string) Civil {
	t.Helper()
	parsed, err := time.Parse(time.DateTime, text)
	if err != nil {
		t.Fatal(err)
	}
	return CivilOf(parsed)
}

func TestCivilMatchesTime(t *testing.T) {
	t.Parallel()
	random := rand.New(rand.NewSource(1))
	for range 20000 {
		want := time.Unix(random.Int63n(8000*365*secondsPerDay)-1000*365*secondsPerDay, 0).UTC()
		got := CivilOf(want)
		if int64(got) != want.Unix() {
			t.Fatalf("CivilOf(%v) = %d, want %d", want, got, want.Unix())
		}
		if midnight := want.Truncate(24 * time.Hour); int64(got.midnight()) != midnight.Unix() {
			t.Fatalf("midnight of %v = %v", want, got.midnight())
		}
	}
}

func TestParseRangeResolve(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	for _, tc := range []struct{ text, from, to string }{
		{"12:30", "2026-12-23 12:30:00", "2026-12-23 12:30:59"},
		{" 12:30 ", "2026-12-23 12:30:00", "2026-12-23 12:30:59"},
		{"12:30:15", "2026-12-23 12:30:15", "2026-12-23 12:30:15"},
		{"12:30..13:00", "2026-12-23 12:30:00", "2026-12-23 13:00:59"},
		{"12:30 .. 13:00", "2026-12-23 12:30:00", "2026-12-23 13:00:59"},
		{"00:00..23:59", "2026-12-23 00:00:00", "2026-12-23 23:59:59"},
		{"12:30..", "2026-12-23 12:30:00", ""},
		{"..13:00:05", "", "2026-12-23 13:00:05"},
		{"2026-12-20", "2026-12-20 00:00:00", "2026-12-20 23:59:59"},
		{"2026-12-20..2026-12-21", "2026-12-20 00:00:00", "2026-12-21 23:59:59"},
		{"2026-12-20 12:30", "2026-12-20 12:30:00", "2026-12-20 12:30:59"},
		{"2026-12-20T12:30:01", "2026-12-20 12:30:01", "2026-12-20 12:30:01"},
		{"20261220-123001", "2026-12-20 12:30:01", "2026-12-20 12:30:01"},
		{"2026-12-20 12:30..13:00", "2026-12-20 12:30:00", "2026-12-20 13:00:59"},
		{"2026-12-20 23:30..2026-12-21 00:30", "2026-12-20 23:30:00", "2026-12-21 00:30:59"},
	} {
		window := mustRange(t, tc.text).Resolve(now)
		if window.HasFrom() != (tc.from != "") || window.HasTo() != (tc.to != "") {
			t.Errorf("%q: HasFrom %v, HasTo %v", tc.text, window.HasFrom(), window.HasTo())
		}
		if tc.from != "" && window.From.String() != tc.from {
			t.Errorf("%q: from %v, want %s", tc.text, window.From, tc.from)
		}
		if tc.to != "" && window.To.String() != tc.to {
			t.Errorf("%q: to %v, want %s", tc.text, window.To, tc.to)
		}
		if window.Margin != baseMargin {
			t.Errorf("%q: margin %d", tc.text, window.Margin)
		}
	}
}

func TestParseRangeErrors(t *testing.T) {
	t.Parallel()
	for _, text := range []string{
		"", " ", "..", "12", "9:30", "12:60", "24:00", "12:30-13:00", "13:00..12:30", "23:30..00:30",
		"12:30..2026-12-20 13:00", "2026-12-20 12:30..2026-12-19", "2026-02-30", "2026-12-20 13:00..12:59",
		"12:30..13:00..14:00", "12:30:15.5", "yesterday",
	} {
		if r, err := ParseRange(text); err == nil {
			t.Errorf("ParseRange(%q) = %+v, want an error", text, r)
		}
	}
}

func TestResolveMarginCoversRepeatedHour(t *testing.T) {
	t.Parallel()
	sofia, err := time.LoadLocation("Europe/Sofia")
	if err != nil {
		t.Skip(err)
	}
	now := time.Date(2026, 12, 23, 10, 0, 0, 0, sofia)
	for text, want := range map[string]Civil{
		"2026-10-25 03:30":                   baseMargin + 3600, // 04:00 is set back to 03:00
		"2026-10-25 01:00..2026-10-25 12:00": baseMargin + 3600,
		"2026-10-25 12:00":                   baseMargin,
		"2026-03-29 03:30":                   baseMargin, // set forward
		"12:30":                              baseMargin,
	} {
		if got := mustRange(t, text).Resolve(now).Margin; got != want {
			t.Errorf("%q: margin %d, want %d", text, got, want)
		}
	}
}

func TestDetectorBuiltinFormats(t *testing.T) {
	t.Parallel()
	reference := at(t, "2026-12-23 18:00:00")
	for _, line := range []string{
		"2026-12-23T12:30:05.123Z INFO started",
		"2026-12-23 12:30:05,123 INFO started",
		"[2026-12-23 12:30:05] started",
		`{"level":"info","time":"2026-12-23T12:30:05+02:00","msg":"x"}`,
		"INFO|20261223-123005|started",
		"INFO|1223-123005|1|stats.go:56|8|13|7|0.21|471h0m21s|MAPREDUCE:STATS|a=1",
		`10.0.0.1 - - [23/Dec/2026:12:30:05 +0200] "GET / HTTP/1.1" 200 1`,
		"2026/12/23 12:30:05 [error] 1#1: x",
		"Dec 23 12:30:05 host sshd[1]: x",
		"2026-12-23 12:30:05",
	} {
		detector := NewDetector(nil, reference)
		if _, ok := detector.Time([]byte(line)); ok || detector.Detected() {
			t.Errorf("%q: has a time before the format is known", line)
		}
		if !detector.Detect([]byte(line + "\n")) {
			t.Errorf("%q: not detected", line)
			continue
		}
		if got, ok := detector.Time([]byte(line)); !ok || got != at(t, "2026-12-23 12:30:05") {
			t.Errorf("%q: Time() = %v, %v", line, got, ok)
		}
	}
}

func TestDetectorNoTimestamp(t *testing.T) {
	t.Parallel()
	for _, line := range []string{
		"", "hello", "2026-13-23 12:30:05", "2026-12-23 24:30:05", "2026-12-23 12:60:05", "2026-12-32 12:30:05",
		"x2026-12-23 12:30:05", "2026-12-23 12:30:051", "Dez 23 12:30:05", "Dec 32 12:30:05", "2026-12-23 12:30",
		strings.Repeat("- ", maxSearchLength) + "2026-12-23 12:30:05",
	} {
		if NewDetector(nil, 0).Detect([]byte(line)) {
			t.Errorf("%q: detected", line)
		}
	}
}

func TestDetectorTakesMostFrequentFormat(t *testing.T) {
	t.Parallel()
	detector := NewDetector(nil, 0)
	detector.Detect([]byte("started 2026/12/01 00:00:00\n" +
		"2026-12-23 12:30:05 a\n\tcaused at 2026-12-01 00:00:00\n2026-12-23 12:30:06 b\n"))
	if got, ok := detector.Time([]byte("2026-12-23 12:30:07 c")); !ok || got != at(t, "2026-12-23 12:30:07") {
		t.Errorf("Time() = %v, %v", got, ok)
	}
	for _, line := range []string{"started 2026/12/01 00:00:00", "\tcaused at 2026-12-01 00:00:00"} {
		if got, ok := detector.Time([]byte(line)); ok {
			t.Errorf("%q: Time() = %v, want none", line, got)
		}
	}
}

func TestYearlessTimestamps(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ reference, line, want string }{
		{"2026-12-23 18:00:00", "Dec 23 12:30:05", "2026-12-23 12:30:05"},
		{"2026-12-23 18:00:00", "Jan  2 12:30:05", "2026-01-02 12:30:05"},
		{"2026-01-02 18:00:00", "Dec 31 12:30:05", "2025-12-31 12:30:05"},
		{"2026-01-02 18:00:00", "Jan  2 23:59:59", "2026-01-02 23:59:59"},
		{"2026-12-31 23:59:58", "Jan  1 00:00:01", "2027-01-01 00:00:01"},
		{"2024-03-01 00:00:00", "Feb 29 12:30:05", "2024-02-29 12:30:05"},
	} {
		detector := NewDetector(nil, at(t, tc.reference))
		detector.Detect([]byte(tc.line))
		if got, ok := detector.Time([]byte(tc.line)); !ok || got != at(t, tc.want) {
			t.Errorf("%q at %s = %v, %v, want %s", tc.line, tc.reference, got, ok, tc.want)
		}
	}
}

func TestCustomFormat(t *testing.T) {
	t.Parallel()
	layouts, err := ParseLayouts([]string{"02.01.2006 15:04", "Mon Jan _2 15:04:05 2006"})
	if err != nil {
		t.Fatal(err)
	}
	for line, want := range map[string]string{
		"23.12.2026 12:30 Uhr":             "2026-12-23 12:30:00",
		"Wed Dec 23 12:30:05 2026 started": "2026-12-23 12:30:05",
	} {
		detector := NewDetector(layouts, 0)
		detector.Detect([]byte(line))
		if got, ok := detector.Time([]byte(line)); !ok || got != at(t, want) {
			t.Errorf("%q = %v, %v, want %s", line, got, ok, want)
		}
	}
}

func TestParseLayoutErrors(t *testing.T) {
	t.Parallel()
	for _, format := range []string{
		"", "2006-01-02", "15:04:05", "2006-01-02 03:04:05PM", "2006-01-02 15:04:05.000", "2006-01-02 15:04:05 MST",
		"%Y-%m-%d %H:%M", "January 02 15:04", "2006-01-02 15:04 2006", "2006-01-Jan 02 15:04", "[2006-01-02 15:04",
	} {
		if _, err := ParseLayout(format); err == nil {
			t.Errorf("ParseLayout(%q) succeeded", format)
		}
	}
}

func TestTimeDoesNotAllocate(t *testing.T) {
	line := []byte("Dec 23 12:30:05 host sshd[1]: x")
	detector := NewDetector(nil, at(t, "2026-12-23 18:00:00"))
	detector.Detect(line)
	if allocs := testing.AllocsPerRun(100, func() { detector.Time(line) }); allocs != 0 {
		t.Errorf("Time() allocates %v times", allocs)
	}
}

func FuzzDetector(f *testing.F) {
	f.Add([]byte("INFO|1223-123005|x\nDec 23 12:30:05 h"))
	f.Add([]byte("2026-12-23T12:30:05\n[23/Dec/2026:12:30:05"))
	f.Fuzz(func(_ *testing.T, sample []byte) {
		detector := NewDetector(nil, 0)
		detector.Detect(sample)
		detector.Time(sample)
	})
}

func BenchmarkDetectorTime(b *testing.B) {
	for name, line := range map[string]string{
		"iso":    "2026-12-23T12:30:05.123Z INFO started the thing with some more text",
		"dtail":  "INFO|1223-123005|1|stats.go:56|8|13|7|0.21|471h0m21s|MAPREDUCE:STATS|a=1",
		"nginx":  `10.0.0.1 - - [23/Dec/2026:12:30:05 +0200] "GET / HTTP/1.1" 200 1`,
		"syslog": "Dec 23 12:30:05 host sshd[1]: x",
	} {
		b.Run(name, func(b *testing.B) {
			detector := NewDetector(nil, 0)
			detector.Detect([]byte(line))
			for b.Loop() {
				detector.Time([]byte(line))
			}
		})
	}
}
