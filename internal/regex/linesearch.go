package regex

import "bytes"

// LineSearch finds the lines of a block of text that a Regex selects, with
// the same answers as Match for every line on its own. It searches the block
// as a whole where the pattern allows it, so lines that are not selected cost
// no call each. It is not safe for concurrent use.
type LineSearch struct {
	re *Regex
	// find returns the first line with a match, whatever the flag of re.
	find  func(re *Regex, lines []byte) (start, end int, ok bool)
	flag  Flag
	block []byte
	at    int

	// The next line with a match, only kept while inverting: the lines before
	// it are selected without looking at them again.
	matchKnown           bool
	matchStart, matchEnd int
}

// NewLineSearch returns a search for the lines re selects. Reset gives it the
// text. re must not change while the search is in use.
func NewLineSearch(re *Regex) LineSearch {
	s := LineSearch{re: re, flag: Noop}
	if len(re.flags) > 0 {
		s.flag = re.flags[0]
	}
	switch {
	case re.isLiteral && bytes.IndexByte(re.literalBytes, '\n') < 0:
		s.find = (*Regex).findLiteral
	case !re.isLiteral && re.lines != nil:
		s.find = (*Regex).findWithLineMatcher
	default:
		s.find = (*Regex).findLineByLine
	}
	return s
}

// Reset starts a search in block. All of its lines end in a newline, except
// possibly the last one. The search borrows block until the next Reset.
func (s *LineSearch) Reset(block []byte) {
	s.block = block
	s.at = 0
	s.matchKnown = false
}

// Next returns the bounds of the next selected line, its newline included. ok
// is false when no selected line is left.
func (s *LineSearch) Next() (start, end int, ok bool) {
	switch s.flag {
	case Noop:
		return s.takeLine()
	case Default:
		start, end, ok = s.find(s.re, s.block[s.at:])
		if !ok {
			s.at = len(s.block)
			return 0, 0, false
		}
		start, end = start+s.at, end+s.at
		s.at = end
		return start, end, true
	case Invert:
		return s.nextInverted()
	default:
		return 0, 0, false // as Match
	}
}

func (s *LineSearch) nextInverted() (start, end int, ok bool) {
	for s.at < len(s.block) {
		if !s.matchKnown {
			s.matchKnown = true
			if start, end, ok = s.find(s.re, s.block[s.at:]); ok {
				s.matchStart, s.matchEnd = start+s.at, end+s.at
			} else {
				s.matchStart, s.matchEnd = len(s.block), len(s.block)
			}
		}
		if s.at < s.matchStart {
			return s.takeLine()
		}
		s.at = s.matchEnd
		s.matchKnown = false
	}
	return 0, 0, false
}

func (s *LineSearch) takeLine() (start, end int, ok bool) {
	if s.at == len(s.block) {
		return 0, 0, false
	}
	start = s.at
	s.at += lineLength(s.block[start:])
	return start, s.at, true
}

// lineLength returns the length of the first line, its newline included.
func lineLength(lines []byte) int {
	if i := bytes.IndexByte(lines, '\n'); i >= 0 {
		return i + 1
	}
	return len(lines)
}

func (r *Regex) findLiteral(lines []byte) (start, end int, ok bool) {
	at := bytes.Index(lines, r.literalBytes)
	if at < 0 || len(lines) == 0 {
		return 0, 0, false
	}
	return bytes.LastIndexByte(lines[:at], '\n') + 1, at + lineLength(lines[at:]), true
}

func (r *Regex) findWithLineMatcher(lines []byte) (start, end int, ok bool) {
	start, end, found, ok := r.lines.FindLine(lines)
	if ok {
		return start, end, found
	}
	return r.findLineByLine(lines)
}

func (r *Regex) findLineByLine(lines []byte) (start, end int, ok bool) {
	for start < len(lines) {
		end = start + lineLength(lines[start:])
		if r.matches(bytes.TrimSuffix(lines[start:end], []byte{'\n'})) {
			return start, end, true
		}
		start = end
	}
	return 0, 0, false
}

// matches reports whether line contains a match, whatever the flag.
func (r *Regex) matches(line []byte) bool {
	if r.isLiteral {
		return bytes.Contains(line, r.literalBytes)
	}
	return r.matchRegexp(line)
}
