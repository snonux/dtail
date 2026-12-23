package regex

import (
	"bytes"
	"math/rand"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// searchedLines returns the lines LineSearch selects, and selectedLines the
// ones Match selects one by one, both with the offset they start at.
func searchedLines(search *LineSearch, block string) []string {
	var lines []string
	search.Reset([]byte(block))
	for {
		start, end, ok := search.Next()
		if !ok {
			return lines
		}
		lines = append(lines, block[:start]+"\x00"+block[start:end])
	}
}

func selectedLines(re *Regex, block string) []string {
	var lines []string
	start := 0
	for line := range strings.Lines(block) {
		if re.Match([]byte(strings.TrimSuffix(line, "\n"))) {
			lines = append(lines, block[:start]+"\x00"+line)
		}
		start += len(line)
	}
	return lines
}

func checkLineSearch(t *testing.T, pattern string, blocks []string) {
	t.Helper()
	regexes := []Regex{NewNoop()}
	for _, flag := range []Flag{Default, Invert} {
		re, err := New(pattern, flag)
		if err != nil {
			t.Fatal(err)
		}
		regexes = append(regexes, re)
	}
	for i := range regexes {
		re := &regexes[i]
		search := NewLineSearch(re)
		for _, block := range blocks {
			if got, want := searchedLines(&search, block), selectedLines(re, block); !slices.Equal(got, want) {
				t.Fatalf("%v selects %q of %q, want %q", re, got, block, want)
			}
		}
	}
}

func TestLineSearchSelectsTheLinesMatchSelects(t *testing.T) {
	t.Parallel()

	blocks := []string{
		"", "\n", "\n\n", "a", "a\n", "a\nb", "a\nb\n", "\na\n\n", "b\nb\nab\nb", "ab\n", "b\na",
		"a\r\n\r\nb\r\n", "\xff\n\ufffd\na", "\xe6\n\x97\xa5\n", "日\n日本\n", "ERROR x\nWARN\nERROR database\n",
		strings.Repeat("INFO nothing here\n", 200) + "WARN here\n" + strings.Repeat("x\n", 50),
	}
	patterns := append([]string{
		"", ".", ".*", "a", "b", "ab", `\.`, "\n", "a\nb", `a\nb`, `\n`, `(?s)a.b`, `^$`, `^a`, `^b$`, `a$`, "$",
		`\r$`, `^\r?$`, `\ba\b`, `\B`, `(?m)^a$`, `\A\w\z`, "日", "日|本$", `\x{FFFD}`, `[^a]`, `x*`, `^x|a`,
		`(?:abcdefgh){1000}`, "a\n?b|b", "(?i)A",
	}, matchPatterns...)
	for _, pattern := range patterns {
		checkLineSearch(t, pattern, blocks)
	}
}

func TestLineSearchOnRandomPatterns(t *testing.T) {
	t.Parallel()

	atoms := []string{
		"a", "b", "ab", "k", "é", "日", ".", `\w`, `\W`, `\b`, `\B`, "^", "$", `\d`, "[^a]", `\s`, " ", `\x{FFFD}`,
		"|", "(", ")", "(?i)", "(?i:", "*", "+", "?", "{2}", `\A`, `\z`, "(?m)", "(?s)", `\n`, "\n",
	}
	characters := []string{
		"a", "a", "b", "b", "ab", "K", "\u212a", "é", "日", " ", "1", "_", "\n", "\n", "\n", "\xff", "\xe6\x97", "\r",
	}
	random := rand.New(rand.NewSource(1))
	concat := func(from []string, count int) string {
		var s strings.Builder
		for range count {
			s.WriteString(from[random.Intn(len(from))])
		}
		return s.String()
	}
	valid := 0
	for range 30000 {
		pattern := concat(atoms, 1+random.Intn(8))
		if _, err := regexp.Compile(pattern); err != nil {
			continue
		}
		valid++
		blocks := make([]string, 4)
		for i := range blocks {
			blocks[i] = concat(characters, random.Intn(40))
		}
		checkLineSearch(t, pattern, blocks)
	}
	if valid < 10000 {
		t.Fatalf("only %d valid patterns were tested", valid)
	}
}

// A pattern the line matcher gives up on in the middle of a block goes on
// with package regexp, without losing or repeating a line.
func TestLineSearchWithThrashingPattern(t *testing.T) {
	t.Parallel()

	// The long line needs more states than the cache holds, within one call:
	// the race detector drops pooled matchers between calls.
	random := rand.New(rand.NewSource(1))
	letters := make([]byte, 200000)
	for i := range letters {
		letters[i] = 'a' + byte(random.Intn(2))
	}
	short := "x\na" + string(letters[:20]) + "c\nab\n"
	block := []byte(short + short + string(letters) + "\n" + short + string(letters) + "c\n" + short)
	const pattern = `a[ab]{20}c`
	re, err := New(pattern, Default)
	if err != nil {
		t.Fatal(err)
	}
	search := NewLineSearch(&re)
	search.Reset(block)
	want := regexp.MustCompile(pattern)
	for line := range bytes.Lines(block) {
		if !want.Match(line) {
			continue
		}
		start, end, ok := search.Next()
		if !ok || !bytes.Equal(block[start:end], line) {
			t.Fatalf("Next() = %q, %t, want %q", block[start:end], ok, line)
		}
	}
	if _, _, ok := search.Next(); ok {
		t.Fatal("Next() returned a line without a match")
	}
	if _, ok := re.lines.Match([]byte("a")); ok {
		t.Fatal("test setup: the line matcher did not give up")
	}
}

func BenchmarkLineSearch(b *testing.B) {
	block := bytes.Repeat(append(bytes.Join(matchLines[:4], []byte{'\n'}), '\n'), 500)
	for _, pattern := range append([]string{"", "ERROR", "nowhere"}, matchPatterns...) {
		re, err := New(pattern, Default)
		if err != nil {
			b.Fatal(err)
		}
		b.Run(pattern, func(b *testing.B) {
			search := NewLineSearch(&re)
			b.SetBytes(int64(len(block)))
			b.ReportAllocs()
			for b.Loop() {
				search.Reset(block)
				for ok := true; ok; {
					_, _, ok = search.Next()
				}
			}
		})
	}
}
