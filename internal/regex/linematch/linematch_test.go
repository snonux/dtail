package linematch

import (
	"errors"
	"math/rand"
	"regexp"
	"strings"
	"sync"
	"testing"
)

// checkAgainstRegexp requires the answer of package regexp for each line.
// Matching all lines twice covers both new and cached states.
func checkAgainstRegexp(t *testing.T, pattern string, p *Program, lines []string) {
	t.Helper()
	re := regexp.MustCompile(pattern)
	for range 2 {
		for _, line := range lines {
			got, ok := p.Match([]byte(line))
			if !ok {
				return
			}
			if want := re.MatchString(line); got != want {
				t.Fatalf("Match(%q) of pattern %q = %t, want %t", line, pattern, got, want)
			}
		}
	}
}

func TestMatchAgreesWithRegexp(t *testing.T) {
	t.Parallel()

	patterns := []string{
		``, `a`, `^`, `$`, `^$`, `^a`, `a$`, `^a$`, `a|b`, `ERROR|WARN`, `[0-9]+ ms$`,
		`(?i)failed`, `(?i)k`, `(?i)s+t`, `(?i)é`, `[^a]`, `[^a-z]+$`, `.`, `.+`, `(?s).`, `(?s)^.$`,
		`\bfoo\b`, `\Bfoo`, `foo\B`, `\b`, `\B`, `^\B`, `\b$`, `(?m)^b`, `(?m)a$`, `(?m)^$`, `\n`, `a\nb`,
		`\Aa`, `a\z`, `\d{3}`, `\pL+`, `\PL`, `\p{Greek}`, `日本`, `[é日]`, `\x{FFFD}`, `[^\x{FFFD}]`,
		`a*?b`, `(a|ab)(c|bcd)$`, `(?:a?){5}a{5}`, `x{0}`, `(^a|b$)`, `a^b`, `[^\x00-\x{10FFFF}]`,
		`\x{10FFFF}`, `[\x{10000}-\x{10FFFF}]`, `\x00`, `^x(a|bc)`, `^HTTP/(1\.0|1\.1|2)`,
		`ab.`, `^ab.`, `(a)b?`, `\b(ab)`, `(?m)^ab`, `\x{FFFD}+`, `^a\x{FFFD}`, `^^ab`, `(^)ab`, `(?:^a|)b`,
	}
	lines := []string{
		"", "a", "b", "ab", "abcd", "ba", "a\nb", "\n", "a\n", "\na", "12 ms", "12 ms ", "ERROR", "xWARN",
		"FAILED", "faiLed", "\u212a", "k", "\u017ft", "ST", "é", "É", "日本", "日", "foo", "foo bar", "xfoo",
		"foox", "_foo", "éfoo", "\xff", "a\xffb", "\xe6\x97", "\ufffd", "\U0010ffff", "\U00010000", "\x00",
		"αβγ", "123", "12", "aaaaa", "aaaa", "xbc", "HTTP/2", "GET x", "a\r", " ",
	}
	for _, pattern := range patterns {
		p, err := Compile(pattern)
		if err != nil {
			t.Fatalf("Compile(%q) error = %v", pattern, err)
		}
		checkAgainstRegexp(t, pattern, p, lines)
	}
}

func TestMatchAgreesWithRegexpOnRandomPatterns(t *testing.T) {
	t.Parallel()

	atoms := []string{
		"a", "b", "ab", "K", "k", "s", "é", "日", ".", `\w`, `\W`, `\b`, `\B`, "^", "$", `\d`, "[a-c]",
		"[^a]", `\s`, " ", `\pL`, `\x{FFFD}`, "|", "(", ")", "(?i)", "(?i:", "*", "+", "?", "{2}", "{0,2}",
		"*?", `\A`, `\z`, "(?m)", "(?s)", `\n`, "[é日]",
	}
	characters := []string{
		"a", "b", "c", "K", "k", "\u212a", "S", "\u017f", "é", "É", "日", " ", "1", "_", "\n", "\xff",
		"\xe6\x97", "\ufffd", "\r", "\x00",
	}
	random := rand.New(rand.NewSource(1))
	concat := func(from []string, count int) string {
		var s strings.Builder
		for range count {
			s.WriteString(from[random.Intn(len(from))])
		}
		return s.String()
	}
	// Tight limits empty the cache all the time; no pattern may thrash, so
	// that every answer is checked.
	tight := limits{tableEntries: 1, setEntries: 256}

	valid := 0
	for range 30000 {
		pattern := concat(atoms, 1+random.Intn(8))
		if _, err := regexp.Compile(pattern); err != nil {
			continue
		}
		valid++
		lines := make([]string, 4)
		for i := range lines {
			lines[i] = concat(characters, random.Intn(12))
		}
		for _, limits := range []limits{defaultLimits, tight} {
			p, err := compile(pattern, limits)
			if err != nil {
				t.Fatalf("compile(%q) error = %v", pattern, err)
			}
			checkAgainstRegexp(t, pattern, p, lines)
			if p.thrashing.Load() {
				t.Fatalf("pattern %q thrashes with limits %+v", pattern, limits)
			}
		}
	}
	if valid < 10000 {
		t.Fatalf("only %d valid patterns were tested", valid)
	}
}

func FuzzMatchAgreesWithRegexp(f *testing.F) {
	f.Add(`(?i)k|^\B.$`, "a\u212a\xff")
	f.Add(`\b\pL{2,3}\b`, "日本 x")
	f.Fuzz(func(t *testing.T, pattern, line string) {
		if _, err := regexp.Compile(pattern); err != nil {
			t.Skip()
		}
		p, err := Compile(pattern)
		if errors.Is(err, ErrUnsupported) {
			t.Skip()
		}
		if err != nil {
			t.Fatalf("Compile(%q) error = %v", pattern, err)
		}
		checkAgainstRegexp(t, pattern, p, []string{line})
	})
}

func TestCompileRejects(t *testing.T) {
	t.Parallel()

	if _, err := Compile(`(`); err == nil || errors.Is(err, ErrUnsupported) {
		t.Fatalf("Compile of an invalid pattern: error = %v, want a syntax error", err)
	}
	if _, err := Compile(`(?:abcdefgh){1000}`); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("Compile of a huge pattern: error = %v, want %v", err, ErrUnsupported)
	}
}

// A pattern whose automaton needs a new state for almost every character is
// handed back to package regexp, instead of building states forever.
func TestThrashingPatternIsDeclined(t *testing.T) {
	t.Parallel()

	const pattern = `a[ab]{20}c`
	p, err := Compile(pattern)
	if err != nil {
		t.Fatal(err)
	}
	re := regexp.MustCompile(pattern)
	random := rand.New(rand.NewSource(1))
	line := make([]byte, 1000)
	for range 1000 {
		for i := range line {
			line[i] = 'a' + byte(random.Intn(2))
		}
		matched, ok := p.Match(line)
		if !ok {
			if _, ok = p.Match([]byte("a")); ok {
				t.Fatal("a declined pattern was accepted again")
			}
			return
		}
		if matched != re.Match(line) {
			t.Fatalf("Match(%q) = %t", line, matched)
		}
	}
	t.Fatal("the pattern was never declined")
}

func TestConcurrentMatch(t *testing.T) {
	t.Parallel()

	p, err := Compile(`[0-9]+ ms$`)
	if err != nil {
		t.Fatal(err)
	}
	var group sync.WaitGroup
	for range 8 {
		group.Go(func() {
			for range 2000 {
				if matched, ok := p.Match([]byte("took 12 ms")); !matched || !ok {
					t.Errorf("Match = %t, %t, want a match", matched, ok)
					return
				}
				if matched, ok := p.Match([]byte("took 12 s")); matched || !ok {
					t.Errorf("Match = %t, %t, want no match", matched, ok)
					return
				}
			}
		})
	}
	group.Wait()
}

// The matcher is tested directly: the pool holding it may drop it at any time.
func TestMatchDoesNotAllocate(t *testing.T) {
	p, err := Compile(`(?i)failed|日+ ms$`)
	if err != nil {
		t.Fatal(err)
	}
	m := newMatcher(p)
	line := []byte("2024-01-01|INFO|日本 processed é in 12 ms")
	m.match(line)
	if allocs := testing.AllocsPerRun(100, func() { m.match(line) }); allocs != 0 {
		t.Fatalf("a match with known states made %v allocations, want 0", allocs)
	}
	// Building states again after the cache was emptied reuses its memory.
	allocs := testing.AllocsPerRun(100, func() {
		m.reset()
		m.match(line)
	})
	if allocs != 0 {
		t.Fatalf("a match with an emptied cache made %v allocations, want 0", allocs)
	}
}
