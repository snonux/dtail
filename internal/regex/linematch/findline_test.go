package linematch

import (
	"bytes"
	"errors"
	"math/rand"
	"regexp"
	"strings"
	"testing"
)

// checkFindLine checks that FindLine finds the lines of text regexp matches,
// one after the other.
func checkFindLine(t *testing.T, pattern string, p *Program, text string) {
	t.Helper()
	re := regexp.MustCompile(pattern)
	at := 0       // where the next search starts
	position := 0 // where the next line starts
	for line := range strings.Lines(text) {
		wantStart := position
		position += len(line)
		if !re.MatchString(strings.TrimSuffix(line, "\n")) {
			continue
		}
		start, end, found, ok := p.FindLine([]byte(text[at:]))
		if !ok {
			t.Fatalf("FindLine(%q) of %q declined", text[at:], pattern)
		}
		if !found || at+start != wantStart || at+end != position {
			t.Fatalf("FindLine(%q) of %q = %d, %d, %t, want %d, %d", text[at:], pattern,
				start, end, found, wantStart-at, position-at)
		}
		at = position
	}
	if start, end, found, ok := p.FindLine([]byte(text[at:])); found || !ok {
		t.Fatalf("FindLine(%q) of %q = %d, %d, %t, %t, want no match", text[at:], pattern, start, end, found, ok)
	}
}

func TestFindLineAgreesWithRegexpOnRandomPatterns(t *testing.T) {
	t.Parallel()

	atoms := []string{
		"a", "b", "ab", "K", "é", "日", ".", `\w`, `\W`, `\b`, `\B`, "^", "$", `\d`, "[a-c]", "[^a]", `\s`,
		`\pL`, `\x{FFFD}`, "|", "(", ")", "(?i)", "(?i:", "*", "+", "?", "{2}", `\A`, `\z`, "(?m)", "(?s)", `\n`,
	}
	// The runs are long enough for the matcher to skip characters.
	characters := []string{
		"a", "b", "c", "K", "\u212a", "é", "ÿ", "日", " ", "1", "_", "\n", "\n", "\n", "\n", "\xff", "\xc3", "\xe6\x97",
		"\ufffd", "\r", strings.Repeat("a", 30), strings.Repeat("é", 10), strings.Repeat("- ", 20),
	}
	random := rand.New(rand.NewSource(2))
	concat := func(from []string, count int) string {
		var s strings.Builder
		for range count {
			s.WriteString(from[random.Intn(len(from))])
		}
		return s.String()
	}
	tight := limits{tableEntries: 1, setEntries: 256}

	valid := 0
	for range 30000 {
		pattern := concat(atoms, 1+random.Intn(8))
		if _, err := regexp.Compile(pattern); err != nil {
			continue
		}
		valid++
		for _, limits := range []limits{defaultLimits, tight} {
			p, err := compile(pattern, limits)
			if err != nil {
				t.Fatalf("compile(%q) error = %v", pattern, err)
			}
			for range 3 {
				checkFindLine(t, pattern, p, concat(characters, random.Intn(40)))
			}
		}
	}
	if valid < 10000 {
		t.Fatalf("only %d valid patterns were tested", valid)
	}
}

func FuzzFindLineAgreesWithRegexp(f *testing.F) {
	f.Add(`(?i)k|^\B.$`, "a\u212a\xff\n\nk")
	f.Add(`ab|^$`, "\xe6\nab\n\n")
	f.Fuzz(func(t *testing.T, pattern, text string) {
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
		checkFindLine(t, pattern, p, text)
	})
}

// Characters of two bytes take a class table, the others a search.
func TestEveryCharacterHasTheClassOfItsRanges(t *testing.T) {
	t.Parallel()

	p, err := Compile(`[\x{7F}-\x{81}é\x{7FF}-\x{801}\x{FFFD}]|\pL`)
	if err != nil {
		t.Fatal(err)
	}
	for r := rune(0x80); r < 0x3000; r++ {
		text := []byte(string(r))
		class, width := p.decode(text)
		if class != p.classOf(r) || width != len(text) {
			t.Fatalf("decode(%q) = %d, %d, want %d, %d", text, class, width, p.classOf(r), len(text))
		}
	}
	for _, text := range []string{"\x80", "\xc0\x80", "\xc1\xbf", "\xc3", "\xc3a", "\xc3\xc3", "\xff\x80"} {
		if class, width := p.decode([]byte(text)); class != p.classOf('\ufffd') || width != 1 {
			t.Fatalf("decode(%q) = %d, %d, want the class of U+FFFD and 1", text, class, width)
		}
	}
}

func TestFindLineDoesNotAllocate(t *testing.T) {
	p, err := Compile(`(?i)failed|日+ ms$`)
	if err != nil {
		t.Fatal(err)
	}
	m := newMatcher(p)
	lines := bytes.Repeat([]byte("2024-01-01|INFO|日本 processed é in 12 ms\n\n"), 10)
	m.findLine(lines)
	if allocs := testing.AllocsPerRun(100, func() { m.findLine(lines) }); allocs != 0 {
		t.Fatalf("a search with known states made %v allocations, want 0", allocs)
	}
}
