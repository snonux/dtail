package linematch

import (
	"bytes"
	"math/rand"
	"regexp"
	"slices"
	"strings"
	"testing"
)

func TestRequiredTexts(t *testing.T) {
	t.Parallel()

	tests := []struct {
		pattern    string
		want       []string
		sufficient bool
	}{
		{`ERROR|WARN`, []string{"ERROR", "WARN"}, true},
		{`(ERROR)|(?:WARN)`, []string{"ERROR", "WARN"}, true},
		{`refused|reset`, []string{"refused", "reset"}, true},
		{`[0-9]+ ms$`, []string{" ms"}, false},
		{`^ERROR`, []string{"ERROR"}, false},
		{`(?:FAILED)+`, []string{"FAILED"}, false},
		{`Y(?:FAILED){2,3}`, []string{"FAILEDFAILED"}, false},
		{`[XY]z`, []string{"Xz", "Yz"}, true},
		{`X?Z`, []string{"Z"}, false},
		{`X*`, nil, false},
		{`X|`, nil, false},
		{`X|.`, nil, false},
		{`A|B|C|D|E|FF`, nil, false},
		{`(?i)error`, nil, false},
		{`(?i)error: X9`, nil, false},
		{`\x{FFFD}Z`, nil, false},
		{"Z\n", nil, false},
		{`[^X]`, nil, false},
		{`e`, []string{"e"}, true},
		{`(?:QX|)Z`, []string{"QXZ", "Z"}, true},
	}
	for _, tt := range tests {
		p, err := Compile(tt.pattern)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, text := range p.required.texts {
			got = append(got, string(text.text))
		}
		if !slices.Equal(got, tt.want) || p.required.sufficient != tt.sufficient {
			t.Errorf("%q requires %q, sufficient %t, want %q, %t", tt.pattern, got, p.required.sufficient,
				tt.want, tt.sufficient)
		}
	}
}

func TestRequiredTextIndex(t *testing.T) {
	t.Parallel()

	random := rand.New(rand.NewSource(1))
	for _, text := range []string{"Z", " ms", "aZb", "aab", "ZZ", "é", "bbb"} {
		required := newRequiredText(text)
		for range 2000 {
			lines := make([]byte, random.Intn(300))
			for i := range lines {
				lines[i] = "aabbbZ ms\xc3\xa9\n"[random.Intn(12)]
			}
			from := random.Intn(len(lines) + 1)
			want := bytes.Index(lines[from:], []byte(text))
			if want < 0 {
				want = len(lines) - from
			}
			if got, _ := required.index(lines, from); got != from+want {
				t.Fatalf("index(%q, %d) of %q = %d, want %d", lines, from, text, got, from+want)
			}
		}
	}
}

// The finder must find the same lines before, while and after it gives up the
// search for required texts.
func TestFinderAgreesWithRegexpWhenItGivesUp(t *testing.T) {
	t.Parallel()

	// The required texts are rare at first and then in nearly every line.
	rare := strings.Repeat("INFO nothing in this line at all\nms 12 ms\n", 1500)
	dense := strings.Repeat("x 1 ms y\nx 12 ms\nERROR x\nERROR 7\nWARN\n\n", 4000)
	for _, tt := range []struct {
		pattern   string
		wantsStop bool
	}{
		{`[0-9]{2} ms$`, true}, {`ERROR [0-9]`, true}, {`^x.* ms$`, false}, {`ERROR|WARN`, false}, {`WARN|7$`, true},
	} {
		p, err := Compile(tt.pattern)
		if err != nil {
			t.Fatal(err)
		}
		re := regexp.MustCompile(tt.pattern)
		finder := p.NewFinder()
		stopped := finder.readAll
		for _, block := range []string{rare, dense, rare + dense, dense + "x 12 ms"} {
			finder.Reset([]byte(block))
			at, position := 0, 0
			for line := range strings.Lines(block) {
				wantStart := position
				position += len(line)
				if !re.MatchString(strings.TrimSuffix(line, "\n")) {
					continue
				}
				start, end, found, ok := finder.Next(at)
				if start != wantStart || end != position || !found || !ok {
					t.Fatalf("Next(%d) of %q = %d, %d, %t, %t, want %d, %d", at, tt.pattern,
						start, end, found, ok, wantStart, position)
				}
				at = end
			}
			if _, _, found, ok := finder.Next(at); found || !ok {
				t.Fatalf("Next of %q found a line without a match", tt.pattern)
			}
		}
		if tt.wantsStop && (stopped || !finder.readAll) {
			t.Errorf("%q: gave up at first %t, at last %t, want only at last", tt.pattern, stopped, finder.readAll)
		}
	}
}
