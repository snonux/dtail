package linematch

import (
	"regexp"
	"regexp/syntax"
	"slices"
	"testing"
	"unicode"
)

// syntaxTests holds every construct of the syntax documented in package
// regexp/syntax, in the order of that documentation, with lines that match and
// lines that do not. The expectations are spelled out, so that they also hold
// the pattern language itself in place, not only the agreement with regexp.
var syntaxTests = []struct {
	name    string
	pattern string
	match   []string
	noMatch []string
}{
	// Single characters.
	{"any character", `^.$`, []string{"a", "é", "日", "\xff", "\x00"}, []string{"", "\n", "ab"}},
	{"any character with s flag", `(?s)^.$`, []string{"a", "\n"}, []string{"", "ab"}},
	{"character class", `^[xyz]$`, []string{"x", "y", "z"}, []string{"a", "", "xy"}},
	{"negated character class", `^[^xyz]$`, []string{"a", "é", "\n", "\xff"}, []string{"x", ""}},
	{"class range", `^[b-d]$`, []string{"b", "c", "d"}, []string{"a", "e", "-"}},
	{"class with literal dash", `^[a-]$`, []string{"a", "-"}, []string{"b"}},
	{"class with literal bracket", `^[]a]$`, []string{"]", "a"}, []string{"["}},
	{"class with escaped bracket", `^[\[\]]$`, []string{"]", "["}, []string{"\\"}},
	{"class with inner caret", `^[a^]$`, []string{"a", "^"}, []string{"b"}},
	{"class with metacharacters", `^[.*+?|()$]$`, []string{".", "*", "|", "$"}, []string{"a"}},
	{"non-ASCII class range", `^[α-ω]$`, []string{"α", "λ", "ω"}, []string{"a", "Ω", "я"}},
	{"class across encoded lengths", `^[a-\x{10000}]$`, []string{"a", "é", "日", "\U00010000"}, []string{"A", "\U00010001"}},
	{"empty class", `[^\x00-\x{10FFFF}]`, nil, []string{"", "a", "\xff", "\n"}},
	{"full class", `^[\x00-\x{10FFFF}]$`, []string{"a", "\n", "\xff", "\U0010ffff"}, []string{""}},

	// Perl classes.
	{"digit", `^\d$`, []string{"0", "9"}, []string{"a", "٣"}},
	{"not digit", `^\D$`, []string{"a", "٣", "\n"}, []string{"5"}},
	{"whitespace", `^\s$`, []string{" ", "\t", "\n", "\f", "\r"}, []string{"a", "\v", "\u00a0"}},
	{"not whitespace", `^\S$`, []string{"a", "\v", "К"}, []string{" ", "\t"}},
	{"word character", `^\w$`, []string{"a", "Z", "0", "_"}, []string{"-", "é"}},
	{"not word character", `^\W$`, []string{"-", "é", "\xff"}, []string{"a", "_"}},
	{"perl class in class", `^[\d_]$`, []string{"1", "_"}, []string{"a"}},
	{"negated perl class in class", `^[\D]$`, []string{"a"}, []string{"1"}},
	{"negation of perl class", `^[^\d\s]$`, []string{"a"}, []string{"1", " "}},

	// Unicode classes.
	{"one-letter unicode class", `^\pN$`, []string{"1", "٣", "Ⅷ"}, []string{"a"}},
	{"named unicode class", `^\p{Greek}$`, []string{"α", "Ω"}, []string{"a", "я"}},
	{"negated one-letter unicode class", `^\PN$`, []string{"a", "\xff"}, []string{"1", "٣"}},
	{"negated named unicode class", `^\P{Greek}$`, []string{"a", "я"}, []string{"α"}},
	{"caret-negated unicode class", `^\p{^Greek}$`, []string{"a"}, []string{"α"}},
	{"unicode category", `^\p{Lu}+$`, []string{"AÉЯ"}, []string{"a", "é"}},
	{"unicode category alias", `^\p{Letter}$`, []string{"a", "日"}, []string{"1"}},
	{"unicode classes in class", `^[\p{Greek}\p{Cyrillic}]+$`, []string{"αя"}, []string{"a"}},
	{"negation of unicode class", `^[^\p{L}]$`, []string{"1", "-"}, []string{"a", "日"}},

	// Composites.
	{"concatenation", `ab`, []string{"ab", "xaby"}, []string{"ba", "a b"}},
	{"alternation", `^(?:ab|cd)$`, []string{"ab", "cd"}, []string{"abcd", "ad"}},
	{"alternation of whole pattern", `^a|b$`, []string{"ax", "xb"}, []string{"xa", "bx"}},
	{"empty alternative", `^(?:a|)$`, []string{"a", ""}, []string{"b"}},
	{"nested alternation", `^(?:a(?:b|c)|d)$`, []string{"ab", "ac", "d"}, []string{"a", "ad"}},
	{"alternatives with a shared prefix", `^(?:foobar|foobaz|foo)$`, []string{"foobar", "foobaz", "foo"}, []string{"fooba"}},

	// Repetitions, greedy and not.
	{"zero or more", `^xa*y$`, []string{"xy", "xay", "xaaay"}, []string{"xby"}},
	{"one or more", `^xa+y$`, []string{"xay", "xaaay"}, []string{"xy"}},
	{"zero or one", `^xa?y$`, []string{"xy", "xay"}, []string{"xaay"}},
	{"n to m", `^a{2,3}$`, []string{"aa", "aaa"}, []string{"a", "aaaa"}},
	{"n or more", `^a{2,}$`, []string{"aa", "aaaaa"}, []string{"a"}},
	{"exactly n", `^a{2}$`, []string{"aa"}, []string{"a", "aaa"}},
	{"exactly zero", `^a{0}$`, []string{""}, []string{"a"}},
	{"zero or more, lazy", `^xa*?y$`, []string{"xy", "xaaay"}, []string{"xby"}},
	{"one or more, lazy", `^xa+?y$`, []string{"xay", "xaaay"}, []string{"xy"}},
	{"zero or one, lazy", `^xa??y$`, []string{"xy", "xay"}, []string{"xaay"}},
	{"n to m, lazy", `^a{2,3}?$`, []string{"aa", "aaa"}, []string{"a", "aaaa"}},
	{"n or more, lazy", `^a{2,}?$`, []string{"aa", "aaaaa"}, []string{"a"}},
	{"exactly n, lazy", `^a{2}?$`, []string{"aa"}, []string{"a", "aaa"}},
	{"lazy digits", `\d+?`, []string{"11", "a1"}, []string{"a"}},
	{"repeated group", `^(?:ab){2}$`, []string{"abab"}, []string{"ab", "aabb"}},
	{"nested repetition", `^(?:a+b*)+$`, []string{"a", "aabba"}, []string{"b", "bab", ""}},
	{"repetition of an empty match", `^(?:a*)*$`, []string{"", "aaa"}, []string{"b"}},
	{"repetition of an assertion", `(?:^)*a`, []string{"a", "ba"}, []string{"b"}},
	{"maximum count", `^a{1000}$`, []string{repeat("a", 1000)}, []string{repeat("a", 999), repeat("a", 1001)}},
	{"brace that is no repetition", `^a{,2}$`, []string{"a{,2}"}, []string{"a", "aa"}},

	// Grouping.
	{"numbered group", `^(ab)+$`, []string{"ab", "abab"}, []string{"a"}},
	{"P-named group", `^(?P<name>ab)$`, []string{"ab"}, []string{"a"}},
	{"named group", `^(?<name>ab)$`, []string{"ab"}, []string{"a"}},
	{"non-capturing group", `^(?:ab)$`, []string{"ab"}, []string{"a"}},
	{"empty group", `^()$`, []string{""}, []string{"a"}},
	{"flag for the rest of a group", `^(?:a(?i)b)c$`, []string{"abc", "aBc"}, []string{"Abc", "abC"}},
	{"flag for a group", `^a(?i:b)c$`, []string{"abc", "aBc"}, []string{"aBC"}},
	{"cleared flag", `(?i)^a(?-i:b)$`, []string{"ab", "Ab"}, []string{"aB"}},
	{"several flags", `(?is)^a.b$`, []string{"A\nB"}, []string{"ab"}},
	{"set and cleared flags", `(?i-s)^a.b$`, []string{"AxB"}, []string{"a\nb"}},

	// The flags one by one.
	{"i flag", `(?i)failed`, []string{"failed", "FAILED", "xFaIlEdy"}, []string{"faile"}},
	{"i flag on a class", `(?i)^[a-c]$`, []string{"a", "C"}, []string{"d", "D"}},
	{"i flag beyond ASCII", `(?i)^привет$`, []string{"привет", "ПРИВЕТ"}, []string{"приве"}},
	{"i flag folding to non-ASCII", `(?i)^ks$`, []string{"KS", "\u212a\u017f"}, []string{"k"}},
	{"i flag folding from non-ASCII", "(?i)^\u212a$", []string{"k", "K", "\u212a"}, []string{"x"}},
	{"m flag, start", `(?m)^b`, []string{"b", "a\nb"}, []string{"ab"}},
	{"m flag, end", `(?m)a$`, []string{"a", "a\nb"}, []string{"ab"}},
	{"without m flag", `^b|a$`, []string{"bx", "xa"}, []string{"x\nb\nx", "x\na\nx"}},
	{"s flag", `(?s)a.b`, []string{"a\nb", "axb"}, []string{"ab"}},
	{"U flag", `(?U)^a+b+?$`, []string{"ab", "aabb"}, []string{"a"}},

	// Empty strings.
	{"start of text", `^a`, []string{"ab"}, []string{"ba", "b\na"}},
	{"end of text", `a$`, []string{"ba"}, []string{"ab", "a\n"}},
	{"start and end", `^$`, []string{""}, []string{"a", "\n"}},
	{"absolute start", `(?m)\Aa`, []string{"ab"}, []string{"b\na"}},
	{"absolute end", `(?m)a\z`, []string{"ba"}, []string{"a\nb"}},
	{"word boundary", `\bfoo\b`, []string{"foo", "a foo.", "éfoo"}, []string{"foox", "_foo"}},
	{"no word boundary", `\Bfoo\B`, []string{"xfoox"}, []string{"foo", "xfoo", "foox"}},
	{"boundary of empty text", `\b`, []string{"a"}, []string{"", "-"}},
	{"no boundary in empty text", `\B`, []string{"", "-", "ab"}, []string{"a"}},
	{"assertion in the middle", `a^b`, nil, []string{"ab", "a^b"}},

	// Escape sequences.
	{"control character escapes", `^\a\f\t\n\r\v$`, []string{"\a\f\t\n\r\v"}, []string{"aftnrv"}},
	{"escaped punctuation", `^\.\*\+\?\(\)\[\]\{\}\|\^\$\\$`, []string{`.*+?()[]{}|^$\`}, []string{"a"}},
	{"octal escape", `^\0101\141$`, nil, []string{"Aa"}},
	{"octal escape of three digits", `^\101$`, []string{"A"}, []string{"a"}},
	{"two-digit hex escape", `^\x41$`, []string{"A"}, []string{"a"}},
	{"braced hex escape", `^\x{65E5}$`, []string{"日"}, []string{"本"}},
	{"quoted text", `^\Qa.b*\E$`, []string{"a.b*"}, []string{"axb"}},
	{"quoted text to the end", `^\Qa.b`, []string{"a.b"}, []string{"axb"}},
	{"escapes in class", `^[\t\x41\.\-\]]$`, []string{"\t", "A", ".", "-", "]"}, []string{"a", "\\"}},

	// POSIX classes.
	{"alnum", `^[[:alnum:]]$`, []string{"a", "Z", "0"}, []string{"_", "é"}},
	{"alpha", `^[[:alpha:]]$`, []string{"a", "Z"}, []string{"0", "é"}},
	{"ascii", `^[[:ascii:]]$`, []string{"a", "\x00", "\x7f"}, []string{"é", "\xff"}},
	{"blank", `^[[:blank:]]$`, []string{" ", "\t"}, []string{"\n", "a"}},
	{"cntrl", `^[[:cntrl:]]$`, []string{"\x00", "\x1f", "\x7f"}, []string{"a", " "}},
	{"digit class", `^[[:digit:]]$`, []string{"0"}, []string{"a"}},
	{"graph", `^[[:graph:]]$`, []string{"!", "~", "a"}, []string{" ", "\x7f"}},
	{"lower", `^[[:lower:]]$`, []string{"a"}, []string{"A"}},
	{"print", `^[[:print:]]$`, []string{" ", "~"}, []string{"\t", "\x7f"}},
	{"punct", `^[[:punct:]]$`, []string{"!", "@", "[", "`", "~"}, []string{"a", " "}},
	{"space", `^[[:space:]]$`, []string{" ", "\v", "\n"}, []string{"a"}},
	{"upper", `^[[:upper:]]$`, []string{"A"}, []string{"a"}},
	{"word", `^[[:word:]]$`, []string{"a", "_", "0"}, []string{"-"}},
	{"xdigit", `^[[:xdigit:]]$`, []string{"f", "F", "9"}, []string{"g"}},
	{"negated posix class", `^[[:^digit:]]$`, []string{"a"}, []string{"0"}},
	{"mixed posix classes", `^[[:digit:][:upper:]x]$`, []string{"0", "A", "x"}, []string{"a"}},

	// Invalid UTF-8 reads as U+FFFD, one byte at a time.
	{"replacement character", `^\x{FFFD}$`, []string{"\ufffd", "\xff"}, []string{"\xe6\x97", "a"}},
	{"truncated character", `^..$`, []string{"\xe6\x97"}, []string{"\xe6\x97\xa5"}},

	// Typical log searches.
	{"alternation of words", `ERROR|WARN`, []string{"x|ERROR|y", "WARN"}, []string{"INFO", "error"}},
	{"duration at the end", `[0-9]+ ms$`, []string{"took 12 ms"}, []string{"took 12 ms.", "ms"}},
	{"address", `\b(?:\d{1,3}\.){3}\d{1,3}\b`, []string{"from 10.1.2.3:80"}, []string{"10.1.2", "version 1.2"}},
	{"dmap table filter", `\|MAPREDUCE:STATS\|`, []string{"1|MAPREDUCE:STATS|a=1"}, []string{"MAPREDUCE:STATS"}},
	{"empty pattern", ``, []string{"", "a"}, nil},
}

func repeat(s string, count int) string {
	return string(slices.Repeat([]byte(s), count))
}

func TestEverySyntaxConstruct(t *testing.T) {
	t.Parallel()

	for _, test := range syntaxTests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			p, err := Compile(test.pattern)
			if err != nil {
				t.Fatalf("Compile(%q) error = %v", test.pattern, err)
			}
			re := regexp.MustCompile(test.pattern)
			check := func(line string, want bool) {
				t.Helper()
				if got := re.MatchString(line); got != want {
					t.Errorf("regexp: %q matching %q = %t, want %t", test.pattern, line, got, want)
				}
				// The second match runs on the states the first one built.
				for range 2 {
					if got, ok := p.Match([]byte(line)); got != want || !ok {
						t.Errorf("%q matching %q = %t (ok %t), want %t", test.pattern, line, got, ok, want)
					}
				}
			}
			for _, line := range test.match {
				check(line, true)
			}
			for _, line := range test.noMatch {
				check(line, false)
			}
		})
	}
}

// TestSyntaxTestsCoverEveryOperator fails when the table above lacks an
// operator of the parser or an instruction of its compiler, for example one
// that a future Go version adds.
func TestSyntaxTestsCoverEveryOperator(t *testing.T) {
	t.Parallel()

	operators := make(map[syntax.Op]bool)
	instructions := make(map[syntax.InstOp]bool)
	var visit func(re *syntax.Regexp)
	visit = func(re *syntax.Regexp) {
		operators[re.Op] = true
		for _, sub := range re.Sub {
			visit(sub)
		}
	}
	for _, test := range syntaxTests {
		re, err := syntax.Parse(test.pattern, syntax.Perl)
		if err != nil {
			t.Fatalf("Parse(%q) error = %v", test.pattern, err)
		}
		visit(re)
		prog, err := syntax.Compile(re.Simplify())
		if err != nil {
			t.Fatalf("Compile(%q) error = %v", test.pattern, err)
		}
		for i := range prog.Inst {
			instructions[prog.Inst[i].Op] = true
		}
	}
	// The parser writes a pattern that matches nothing as an empty class, not
	// as OpNoMatch, which is the operator before OpEmptyMatch.
	for op := syntax.OpEmptyMatch; op <= syntax.OpAlternate; op++ {
		if !operators[op] {
			t.Errorf("no pattern uses operator %v", op)
		}
	}
	for op := syntax.InstAlt; op <= syntax.InstRuneAnyNotNL; op++ {
		// Go's compiler defines InstAltMatch but does not emit it.
		if !instructions[op] && op != syntax.InstAltMatch {
			t.Errorf("no pattern uses instruction %v", op)
		}
	}
}

// TestEveryUnicodeClass matches every \p{Name} and \P{Name} against the
// characters at both ends of each range of its table and around them.
func TestEveryUnicodeClass(t *testing.T) {
	t.Parallel()

	for _, tables := range []map[string]*unicode.RangeTable{unicode.Categories, unicode.Scripts} {
		for name, table := range tables {
			var lines []string
			add := func(low, high rune) {
				for _, r := range []rune{low - 1, low, high, high + 1} {
					if r >= 0 {
						lines = append(lines, string(r))
					}
				}
			}
			for _, r := range table.R16 {
				add(rune(r.Lo), rune(r.Hi))
			}
			for _, r := range table.R32 {
				add(rune(r.Lo), rune(r.Hi))
			}
			for _, pattern := range []string{`^\p{` + name + `}$`, `^\P{` + name + `}$`, `(?i)^\p{` + name + `}$`} {
				if _, err := regexp.Compile(pattern); err != nil {
					t.Fatalf("regexp.Compile(%q) error = %v", pattern, err)
				}
				p, err := Compile(pattern)
				if err != nil {
					t.Fatalf("Compile(%q) error = %v", pattern, err)
				}
				checkAgainstRegexp(t, pattern, p, lines)
				if p.thrashing.Load() {
					t.Fatalf("pattern %q was not fully checked", pattern)
				}
			}
		}
	}
}

// Everything regexp rejects is an error here too.
func TestInvalidSyntaxIsRejected(t *testing.T) {
	t.Parallel()

	for _, pattern := range []string{
		`(`, `)`, `[`, `[a`, `[b-a]`, `*`, `+a`, `a**`, `a{2,1}`, `a{1001}`, `\`, `\8`, `\1`, `(a)\1`,
		`(?=a)`, `(?!a)`, `(?<=a)`, `(?<!a)`, `(?>a)`, `a*+`, `\C`, `\Z`, `\h`, `\pX`, `\p{Nope}`,
		`[[:nope:]]`, `(?P<n>a)(?P<n>b)`, `(?z)a`, "\xff", `\x{110000}`,
	} {
		_, wantErr := regexp.Compile(pattern)
		_, err := Compile(pattern)
		if (err == nil) != (wantErr == nil) {
			t.Errorf("Compile(%q) error = %v, regexp has %v", pattern, err, wantErr)
		}
	}
}
