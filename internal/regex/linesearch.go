package regex

import (
	"bytes"

	"github.com/mimecast/dtail/internal/regex/linematch"
)

// LineSearch finds the lines of a block of text that a Regex selects, with
// the same answers as Match for every line on its own. It searches the block
// as a whole where the pattern allows it, so lines that are not selected cost
// no call each. It is not safe for concurrent use.
type LineSearch struct {
	re *Regex
	// find returns the first line of block with a match at or after from,
	// whatever the flag of re.
	find func(s *LineSearch, from int) (start, end int, ok bool)
	// finder is only set for patterns the line matcher supports.
	finder *linematch.Finder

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
		s.find = (*LineSearch).findLiteral
	case !re.isLiteral && re.lines != nil:
		s.find = (*LineSearch).findWithLineMatcher
		s.finder = re.lines.NewFinder()
	default:
		s.find = (*LineSearch).findLineByLine
	}
	return s
}

// Reset starts a search in block. All of its lines end in a newline, except
// possibly the last one. The search borrows block until the next Reset.
func (s *LineSearch) Reset(block []byte) {
	s.block = block
	s.at = 0
	s.matchKnown = false
	if s.finder != nil {
		s.finder.Reset(block)
	}
}

// Next returns the bounds of the next selected line, its newline included. ok
// is false when no selected line is left.
func (s *LineSearch) Next() (start, end int, ok bool) {
	switch s.flag {
	case Noop:
		return s.takeLine()
	case Default:
		if start, end, ok = s.find(s, s.at); !ok {
			s.at = len(s.block)
			return 0, 0, false
		}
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
			if s.matchStart, s.matchEnd, ok = s.find(s, s.at); !ok {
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

func (s *LineSearch) findLiteral(from int) (start, end int, ok bool) {
	lines := s.block[from:]
	at := bytes.Index(lines, s.re.literalBytes)
	if at < 0 || len(lines) == 0 {
		return 0, 0, false
	}
	return from + bytes.LastIndexByte(lines[:at], '\n') + 1, from + at + lineLength(lines[at:]), true
}

func (s *LineSearch) findWithLineMatcher(from int) (start, end int, ok bool) {
	start, end, found, ok := s.finder.Next(from)
	if ok {
		return start, end, found
	}
	return s.findLineByLine(from)
}

func (s *LineSearch) findLineByLine(from int) (start, end int, ok bool) {
	for start = from; start < len(s.block); start = end {
		end = start + lineLength(s.block[start:])
		if s.re.matches(bytes.TrimSuffix(s.block[start:end], []byte{'\n'})) {
			return start, end, true
		}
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
