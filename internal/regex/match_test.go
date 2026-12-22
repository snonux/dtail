package regex

import (
	"regexp"
	"testing"
)

var matchPatterns = []string{
	`ERROR|WARN`,
	`(?i)failed`,
	`[0-9]+ ms$`,
	`\pL+x[0-9]`,
	`ERROR.*database`,
	`user99[0-9]+ in`,
	`^2024-12-28 23:59`,
	`\|10\.99\.[0-9]+\.7\|`,
}

var matchLines = [][]byte{
	[]byte("2024-02-16 14:30:41.388|INFO|srv107|10.48.249.14|worker-49|Scheduled job 8271 finished with exit status 2089"),
	[]byte("2024-12-28 23:59:51.234|WARN|srv052|10.99.15.7|worker-3|Request processed for user99913 in 17 ms"),
	[]byte("2024-11-07 13:46:01.540|ERROR|srv113|10.224.253.119|worker-44|Failed to connect to database db7: timeout"),
	[]byte("2024-11-07 13:46:01.541|DEBUG|srv113|10.224.253.119|worker-4|Cache lookup key session:1206 took 3 us"),
	{},
	[]byte("\xff\ufffd"),
}

func TestMatchAgreesWithRegexp(t *testing.T) {
	t.Parallel()

	for _, pattern := range append([]string{`\x{FFFD}+$`, `(?i)k`, `^$`, `^a|b`}, matchPatterns...) {
		want := regexp.MustCompile(pattern)
		r, err := New(pattern, Default)
		if err != nil {
			t.Fatal(err)
		}
		inverted, err := New(pattern, Invert)
		if err != nil {
			t.Fatal(err)
		}
		for _, line := range matchLines {
			if got := r.Match(line); got != want.Match(line) {
				t.Errorf("Match(%q) of %q = %t", line, pattern, got)
			}
			if got := inverted.Match(line); got == want.Match(line) {
				t.Errorf("inverted Match(%q) of %q = %t", line, pattern, got)
			}
		}
	}
}

func BenchmarkMatchPatterns(b *testing.B) {
	for _, pattern := range matchPatterns {
		r, err := New(pattern, Default)
		if err != nil {
			b.Fatal(err)
		}
		size := 0
		for _, line := range matchLines[:4] {
			size += len(line)
		}
		run := func(name string, match func([]byte) bool) {
			b.Run(pattern+"/"+name, func(b *testing.B) {
				b.SetBytes(int64(size))
				b.ReportAllocs()
				for b.Loop() {
					for _, line := range matchLines[:4] {
						match(line)
					}
				}
			})
		}
		run("Regex", r.Match)
		run("Regexp", r.re.Match)
	}
}
