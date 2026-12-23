package linematch

import (
	"bytes"
	"errors"
	"regexp/syntax"
	"slices"
	"sync"
	"sync/atomic"
	"unicode"
	"unicode/utf8"
)

const (
	// maxInstructions bounds the program, and so the size of one state.
	maxInstructions = 4096
	// maxClasses bounds the width of a transition table row. With the three
	// special columns, a column still fits into a byte.
	maxClasses = 253
	// maxClassWork bounds the work of deriving the character classes, in
	// instruction matches, so that compiling a pattern stays cheap.
	maxClassWork = 1 << 20
	// maxTwoByteRune is the last character with a two-byte encoding.
	maxTwoByteRune = 0x7FF
)

// ErrUnsupported is returned by Compile for a pattern whose automaton would
// be too expensive. The caller matches such a pattern with package regexp.
var ErrUnsupported = errors.New("pattern unsupported by the line matcher")

// Program is a compiled pattern. It is safe for concurrent use.
type Program struct {
	insts []syntax.Inst
	start uint32
	// anchored programs can only match at the beginning of the text.
	anchored bool
	// lookaround programs contain an empty-width assertion (^ $ \b ...), so a
	// state must also remember what kind of character precedes it.
	lookaround bool
	// prefix is the text every match begins with, possibly empty.
	prefix []byte

	// required is what every line with a match contains.
	required requirement

	// Characters which no instruction tells apart share a class. Class i of
	// a character c is classes[j] for the last starts[j] <= c.
	starts []rune
	// classes is parallel to starts.
	classes []uint8
	// twoByteClasses holds the class of every character of up to two bytes.
	twoByteClasses [maxTwoByteRune + 1]uint8
	// representatives holds one character of each class.
	representatives []rune
	// columns holds the column of every byte in a transition table row: the
	// class of a single-byte character, or multiByte.
	columns [256]uint8
	// columnsOfLines is columns for reading several lines at once: a newline
	// is the end of a line.
	columnsOfLines [256]uint8

	limits   limits
	matchers sync.Pool
	// thrashing is set once the automaton of this pattern turned out to need
	// a new state for nearly every character, which is slower than regexp.
	thrashing atomic.Bool
}

// Compile compiles a pattern in the syntax of package regexp. It returns the
// syntax error of an invalid pattern, and ErrUnsupported for a valid pattern
// that is too large.
func Compile(pattern string) (*Program, error) {
	return compile(pattern, defaultLimits)
}

func compile(pattern string, limits limits) (*Program, error) {
	parsed, err := syntax.Parse(pattern, syntax.Perl)
	if err != nil {
		return nil, err
	}
	parsed = parsed.Simplify()
	prog, err := syntax.Compile(parsed)
	if err != nil {
		return nil, err
	}
	if len(prog.Inst) > maxInstructions {
		return nil, ErrUnsupported
	}
	p := &Program{
		insts:    prog.Inst,
		start:    uint32(prog.Start),
		anchored: prog.StartCond()&syntax.EmptyBeginText != 0,
		limits:   limits,
	}
	for i := range prog.Inst {
		if prog.Inst[i].Op == syntax.InstEmptyWidth {
			p.lookaround = true
			break
		}
	}
	p.prefix = p.literalPrefix()
	p.required = newRequirement(parsed)
	if err := p.buildClasses(); err != nil {
		return nil, err
	}
	p.matchers.New = func() any { return newMatcher(p) }
	return p, nil
}

// Match reports whether line contains a match. ok is false when the automaton
// does not pay off for this pattern; matched is meaningless then, and the
// caller must use package regexp instead.
func (p *Program) Match(line []byte) (matched, ok bool) {
	// Most lines usually lack the text a match requires, and searching for it
	// is much faster than reading the line character by character.
	switch {
	case p.anchored:
		if !bytes.HasPrefix(line, p.prefix) {
			return false, true
		}
	case len(p.required.texts) > 0:
		if !p.required.isIn(line) {
			return false, true
		}
		if p.required.sufficient {
			return true, true
		}
	case !bytes.Contains(line, p.prefix):
		return false, true
	}
	return p.matchCandidate(line)
}

// matchCandidate is Match for a line that has the prefix.
func (p *Program) matchCandidate(line []byte) (matched, ok bool) {
	if p.thrashing.Load() {
		return false, false
	}
	m := p.matchers.Get().(*matcher)
	matched, ok = m.match(line)
	p.matchers.Put(m)
	if !ok {
		p.thrashing.Store(true)
	}
	return matched, ok
}

// FindLine returns the bounds of the first line that contains a match, its
// newline included. Every line of lines ends in a newline, except possibly the
// last one, and is matched without it. As for Match, everything else is
// meaningless when ok is false.
func (p *Program) FindLine(lines []byte) (start, end int, found, ok bool) {
	if len(p.prefix) > 0 {
		return p.findLineWithPrefix(lines)
	}
	if p.thrashing.Load() {
		return 0, 0, false, false
	}
	m := p.matchers.Get().(*matcher)
	start, end, found, ok = m.findLine(lines)
	p.matchers.Put(m)
	if !ok {
		p.thrashing.Store(true)
	}
	return start, end, found, ok
}

// findLineWithPrefix only matches the lines that contain the prefix.
func (p *Program) findLineWithPrefix(lines []byte) (start, end int, found, ok bool) {
	for start < len(lines) {
		if !p.anchored {
			at := bytes.Index(lines[start:], p.prefix)
			if at < 0 {
				return 0, 0, false, true
			}
			start += bytes.LastIndexByte(lines[start:start+at], '\n') + 1
		}
		line := lines[start:]
		end = len(lines)
		if i := bytes.IndexByte(line, '\n'); i >= 0 {
			line = line[:i]
			end = start + i + 1
		}
		if !p.anchored || bytes.HasPrefix(line, p.prefix) {
			if found, ok = p.matchCandidate(line); found || !ok {
				return start, end, found, ok
			}
		}
		start = end
	}
	return 0, 0, false, true
}

// literalPrefix returns the text every match begins with, after the beginning
// of the text if the program is anchored.
func (p *Program) literalPrefix() []byte {
	var prefix []byte
	inst := &p.insts[p.start]
	for {
		switch {
		case inst.Op == syntax.InstNop || inst.Op == syntax.InstCapture:
		case inst.Op == syntax.InstEmptyWidth && len(prefix) == 0 &&
			syntax.EmptyOp(inst.Arg) == syntax.EmptyBeginText:
		case inst.Op == syntax.InstRune1 && syntax.Flags(inst.Arg)&syntax.FoldCase == 0 &&
			inst.Rune[0] != utf8.RuneError: // which also matches invalid UTF-8
			prefix = utf8.AppendRune(prefix, inst.Rune[0])
		default:
			return prefix
		}
		inst = &p.insts[inst.Out]
	}
}

// characterTest is an instruction reduced to what decides the characters it
// matches. The copies of a repeated class (\pL{50}) share their rune slice, so
// they compare equal and are only evaluated once.
type characterTest struct {
	op    syntax.InstOp
	first *rune
	count int
	flags uint32
}

// buildClasses partitions all characters into classes. Within the intervals
// between two neighboring range boundaries of the program, no instruction
// tells characters apart; intervals with equal test results share a class.
func (p *Program) buildClasses() error {
	boundaries := map[rune]struct{}{0: {}}
	addRange := func(low, high rune) {
		boundaries[low] = struct{}{}
		if high < unicode.MaxRune {
			boundaries[high+1] = struct{}{}
		}
	}
	if p.lookaround {
		// The assertions tell a newline and word characters from the rest.
		addRange('\n', '\n')
		addRange('0', '9')
		addRange('A', 'Z')
		addRange('_', '_')
		addRange('a', 'z')
	}

	seen := make(map[characterTest]struct{})
	var tests []*syntax.Inst
	for i := range p.insts {
		inst := &p.insts[i]
		test := characterTest{op: inst.Op}
		switch inst.Op {
		case syntax.InstRune, syntax.InstRune1:
			test.count, test.flags = len(inst.Rune), inst.Arg
			if len(inst.Rune) > 0 {
				test.first = &inst.Rune[0]
			}
		case syntax.InstRuneAny, syntax.InstRuneAnyNotNL:
		default:
			continue
		}
		if _, ok := seen[test]; ok {
			continue
		}
		seen[test] = struct{}{}
		tests = append(tests, inst)

		switch {
		case inst.Op == syntax.InstRuneAnyNotNL:
			addRange('\n', '\n')
		case len(inst.Rune) == 1:
			r := inst.Rune[0]
			addRange(r, r)
			if syntax.Flags(inst.Arg)&syntax.FoldCase != 0 {
				for f := unicode.SimpleFold(r); f != r; f = unicode.SimpleFold(f) {
					addRange(f, f)
				}
			}
		default:
			for j := 0; j+1 < len(inst.Rune); j += 2 {
				addRange(inst.Rune[j], inst.Rune[j+1])
			}
		}
	}
	if len(boundaries)*(len(tests)+1) > maxClassWork {
		return ErrUnsupported
	}

	for r := range boundaries {
		p.starts = append(p.starts, r)
	}
	slices.Sort(p.starts)
	p.classes = make([]uint8, len(p.starts))

	index := make(map[string]int)
	signature := make([]byte, 1+len(tests))
	for i, r := range p.starts {
		signature[0] = 0
		if p.lookaround {
			signature[0] = byte(contextAfter(r))
		}
		for j, test := range tests {
			signature[j+1] = 0
			if test.MatchRune(r) {
				signature[j+1] = 1
			}
		}
		class, ok := index[string(signature)]
		if !ok {
			class = len(p.representatives)
			if class == maxClasses {
				return ErrUnsupported
			}
			index[string(signature)] = class
			p.representatives = append(p.representatives, r)
		}
		p.classes[i] = uint8(class)
	}
	for i, r := range p.starts {
		if r > maxTwoByteRune {
			break
		}
		end := rune(len(p.twoByteClasses))
		if i+1 < len(p.starts) {
			end = min(end, p.starts[i+1])
		}
		for ; r < end; r++ {
			p.twoByteClasses[r] = p.classes[i]
		}
	}
	for c := range p.columns {
		if c < utf8.RuneSelf {
			p.columns[c] = p.twoByteClasses[c]
		} else {
			p.columns[c] = uint8(p.multiByte())
		}
	}
	p.columnsOfLines = p.columns
	p.columnsOfLines['\n'] = uint8(p.endOfLine())
	return nil
}

// The columns of a transition table row: one per class, then endOfText, then
// endOfLine, then multiByte. The last one is never filled in, so that a byte
// of a longer character always leaves the fast path of the matcher.
func (p *Program) endOfText() int { return len(p.representatives) }
func (p *Program) endOfLine() int { return len(p.representatives) + 1 }
func (p *Program) multiByte() int { return len(p.representatives) + 2 }

// decode returns the class and the length of the first character of text, which
// is not a single-byte character.
func (p *Program) decode(text []byte) (class uint8, width int) {
	if len(text) >= 2 && 0xC2 <= text[0] && text[0] <= 0xDF && text[1]&0xC0 == 0x80 {
		return p.twoByteClasses[int(text[0]&0x1F)<<6|int(text[1]&0x3F)], 2
	}
	r, width := utf8.DecodeRune(text)
	return p.classOf(r), width
}

// classOf returns the class of any character.
func (p *Program) classOf(r rune) uint8 {
	i, found := slices.BinarySearch(p.starts, r)
	if !found {
		i-- // starts[0] is 0, so there always is a smaller start.
	}
	return p.classes[i]
}

// context is what an empty-width assertion can tell about the character
// before the current position.
type context uint8

const (
	contextOther context = iota
	contextWord
	contextNewline
	contextStart // there is no character before
)

func contextAfter(r rune) context {
	switch {
	case r == '\n':
		return contextNewline
	case syntax.IsWordChar(r):
		return contextWord
	default:
		return contextOther
	}
}

// representative returns a character that leaves the given context, in the
// form syntax.EmptyOpContext expects.
func (c context) representative() rune {
	switch c {
	case contextStart:
		return -1
	case contextNewline:
		return '\n'
	case contextWord:
		return 'a'
	default:
		return ' '
	}
}
