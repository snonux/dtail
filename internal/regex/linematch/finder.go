package linematch

import "bytes"

const (
	// The cost of searching for required texts is measured in characters the
	// matcher could have read in the same time.
	missCost           = 8
	candidateCost      = 24
	bytesPerComparison = 4 // of bytes.Index with a common first byte

	// With more misses than this, requiredText.index leaves it to bytes.Index.
	toleratedMisses = 4
	bytesPerMiss    = 32

	// minSearched is how many characters to search before judging the cost.
	minSearched = 32 * 1024
)

// Finder finds the lines of a text that contain a match, like
// Program.FindLine, but keeps what it learned about the text from call to
// call: it searches for the texts a match requires and only matches the lines
// that contain one. It gives that up when it does not pay off. It is not safe
// for concurrent use.
type Finder struct {
	program *Program
	lines   []byte
	// next holds the next position of each required text, -1 if unknown.
	next []int

	searched, cost int
	readAll        bool // do not search for the required texts
}

// NewFinder returns a finder for the matches of p. Reset gives it the lines.
func (p *Program) NewFinder() *Finder {
	return &Finder{
		program: p,
		next:    make([]int, len(p.required.texts)),
		// Checking the start of every line for the prefix is faster.
		readAll: len(p.required.texts) == 0 || p.anchored && len(p.prefix) > 0,
	}
}

// Reset sets the lines, in the form Program.FindLine takes them.
func (f *Finder) Reset(lines []byte) {
	f.lines = lines
	for i := range f.next {
		f.next[i] = -1
	}
}

// Next returns the first line with a match at or after from, the start of a
// line. from must not decrease until the next Reset. The results are those of
// Program.FindLine, but with positions in all lines.
func (f *Finder) Next(from int) (start, end int, found, ok bool) {
	for !f.readAll {
		at := f.nextRequired(from)
		if at == len(f.lines) {
			f.searched += at - from
			f.judge()
			return 0, 0, false, true
		}
		start = from + bytes.LastIndexByte(f.lines[from:at], '\n') + 1
		end = len(f.lines)
		line := f.lines[start:]
		if i := bytes.IndexByte(f.lines[at:], '\n'); i >= 0 {
			end = at + i + 1
			line = f.lines[start : end-1]
		}
		f.searched += end - from
		f.cost += candidateCost
		found, ok = true, true
		if !f.program.required.sufficient {
			f.cost += len(line)
			found, ok = f.program.matchCandidate(line)
		}
		f.judge()
		if found || !ok {
			return start, end, found, ok
		}
		from = end
	}
	start, end, found, ok = f.program.FindLine(f.lines[from:])
	return from + start, from + end, found, ok
}

func (f *Finder) nextRequired(from int) int {
	at := len(f.lines)
	for i := range f.next {
		if f.next[i] < from {
			var cost int
			f.next[i], cost = f.program.required.texts[i].index(f.lines, from)
			f.cost += cost
		}
		at = min(at, f.next[i])
	}
	return at
}

// judge gives up the search for required texts when FindLine is likely to be
// faster. That is sooner the case if it can search for a prefix.
func (f *Finder) judge() {
	affordable := f.searched / 2
	if len(f.program.prefix) > 0 {
		affordable = f.searched / 8
	}
	if f.searched >= minSearched && f.cost > affordable {
		f.readAll = true
	}
}
