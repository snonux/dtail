package linematch

import (
	"regexp/syntax"
	"slices"
	"unicode/utf8"
)

// limits bound the memory of one matcher. States are cached until a limit is
// reached; then the cache is emptied and fills again.
type limits struct {
	tableEntries int // transition table entries
	setEntries   int // instructions in all states together
	// charactersPerState is how many characters a full cache must have
	// served per state to be worth keeping; below it, the pattern thrashes.
	charactersPerState int
}

var defaultLimits = limits{
	tableEntries:       1 << 16, // 256 KiB
	setEntries:         1 << 16, // 256 KiB
	charactersPerState: 10,
}

// A state is identified by the offset of its row in the transition table, so
// following a transition takes no multiplication. The rows of the special
// states hold no transitions.
const (
	unknownState = iota // the transition was not computed yet
	matchState          // the line matches, whatever follows
	deadState           // the line cannot match any more
	specialStates
)

// matcher is the lazily built automaton of a Program: a state is the set of
// instructions the program can be at after the characters read so far. All of
// its memory is reused, so once the states of the input are known, matching
// does not allocate. It is not safe for concurrent use.
type matcher struct {
	program *Program
	// stride is the length of a row: one column per class, and one for the
	// end of the text.
	stride    uint32
	maxStates int

	table  []uint32
	states []state
	// sets holds the instructions of all states, one state after the other.
	sets []uint32
	// byHash holds the latest state of each hash; state.sameHash links the
	// others.
	byHash map[uint64]uint32
	start  uint32
	// characters counts what was read since the cache was last empty.
	characters int

	// Scratch space of transition.
	pending []uint32
	next    []uint32
	visited []uint32 // visited[i] == visit: instruction i was visited
	visit   uint32
}

type state struct {
	setStart, setEnd uint32
	sameHash         uint32
	context          context
}

func newMatcher(program *Program) *matcher {
	stride := len(program.representatives) + 1
	m := &matcher{
		program:   program,
		stride:    uint32(stride),
		maxStates: max(program.limits.tableEntries/stride, specialStates+2),
		byHash:    make(map[uint64]uint32),
		visited:   make([]uint32, len(program.insts)),
	}
	m.reset()
	return m
}

// reset empties the cache and keeps its memory.
func (m *matcher) reset() {
	clear(m.byHash)
	m.sets = m.sets[:0]
	m.states = append(m.states[:0], make([]state, specialStates)...)
	m.table = m.table[:0]
	for range specialStates {
		m.addRow()
	}
	m.characters = 0

	m.next = m.next[:0]
	if m.program.anchored {
		// Unanchored programs start at every character, see transition.
		m.next = append(m.next, m.program.start)
	}
	m.start = m.stateOfNext(contextStart)
}

func (m *matcher) addRow() {
	m.table = slices.Grow(m.table, int(m.stride))
	row := m.table[len(m.table) : len(m.table)+int(m.stride)]
	clear(row)
	m.table = m.table[:len(m.table)+int(m.stride)]
}

func (m *matcher) match(line []byte) (matched, ok bool) {
	var (
		ascii = &m.program.ascii
		table = m.table
		match = matchState * m.stride
		dead  = deadState * m.stride
		at    = m.start
		// line[:counted] is included in m.characters.
		counted = 0
	)
	for i := 0; i < len(line); {
		var class uint8
		width := 1
		if c := line[i]; c < utf8.RuneSelf {
			class = ascii[c]
		} else {
			var r rune
			r, width = utf8.DecodeRune(line[i:])
			class = m.program.classOf(r)
		}
		to := table[at+uint32(class)]
		if to <= dead {
			if to == unknownState {
				m.characters += i - counted
				counted = i
				if to, ok = m.transition(at, int(class)); !ok {
					return false, false
				}
				table = m.table
			}
			switch to {
			case match:
				m.characters += i - counted
				return true, true
			case dead:
				m.characters += i - counted
				return false, true
			}
		}
		at = to
		i += width
	}
	m.characters += len(line) - counted

	end := len(m.program.representatives)
	to := table[at+uint32(end)]
	if to == unknownState {
		if to, ok = m.transition(at, end); !ok {
			return false, false
		}
	}
	return to == match, true
}

// transition computes and caches the state that follows the state from on a
// character of the given class, or at the end of the text for the class after
// the last one. ok is false when the pattern thrashes.
func (m *matcher) transition(from uint32, class int) (to uint32, ok bool) {
	p := m.program
	atEnd := class == len(p.representatives)
	r := rune(-1)
	if !atEnd {
		r = p.representatives[class]
	}
	source := m.states[from/m.stride]
	satisfied := syntax.EmptyOpContext(source.context.representative(), r)

	m.visit++
	if m.visit == 0 { // wrapped around: old marks would look current
		clear(m.visited)
		m.visit = 1
	}
	m.next = m.next[:0]
	m.pending = append(m.pending[:0], m.sets[source.setStart:source.setEnd]...)
	if !p.anchored {
		m.pending = append(m.pending, p.start)
	}
	for len(m.pending) > 0 {
		pc := m.pending[len(m.pending)-1]
		m.pending = m.pending[:len(m.pending)-1]
		if m.visited[pc] == m.visit {
			continue
		}
		m.visited[pc] = m.visit

		switch inst := &p.insts[pc]; inst.Op {
		case syntax.InstMatch:
			to = matchState * m.stride
			m.table[from+uint32(class)] = to
			return to, true
		case syntax.InstAlt, syntax.InstAltMatch:
			m.pending = append(m.pending, inst.Out, inst.Arg)
		case syntax.InstCapture, syntax.InstNop:
			m.pending = append(m.pending, inst.Out)
		case syntax.InstEmptyWidth:
			if syntax.EmptyOp(inst.Arg)&^satisfied == 0 {
				m.pending = append(m.pending, inst.Out)
			}
		case syntax.InstFail:
		default:
			if !atEnd && inst.MatchRune(r) {
				m.next = append(m.next, inst.Out)
			}
		}
	}

	if atEnd || (p.anchored && len(m.next) == 0) {
		to = deadState * m.stride
		m.table[from+uint32(class)] = to
		return to, true
	}

	slices.Sort(m.next)
	m.next = slices.Compact(m.next)
	after := contextOther
	if p.lookaround {
		after = contextAfter(r)
	}
	if to, ok = m.find(after); ok {
		m.table[from+uint32(class)] = to
		return to, true
	}
	if len(m.states) >= m.maxStates || len(m.sets)+len(m.next) > p.limits.setEntries {
		if m.characters < p.limits.charactersPerState*len(m.states) {
			return 0, false
		}
		// from is gone after the reset, and with it the transition: only the
		// new state is kept, and the reading goes on from there.
		m.pending = append(m.pending[:0], m.next...)
		m.reset()
		m.next = append(m.next[:0], m.pending...)
		return m.stateOfNext(after), true
	}
	to = m.stateOfNext(after)
	m.table[from+uint32(class)] = to
	return to, true
}

// find looks for the state with the instructions in next, which are sorted.
func (m *matcher) find(after context) (uint32, bool) {
	at, ok := m.byHash[hash(m.next, after)]
	for ok && at != unknownState {
		s := &m.states[at/m.stride]
		if s.context == after && slices.Equal(m.sets[s.setStart:s.setEnd], m.next) {
			return at, true
		}
		at = s.sameHash
	}
	return 0, false
}

// stateOfNext returns the state with the instructions in next, which are
// sorted, and adds it to the cache if needed.
func (m *matcher) stateOfNext(after context) uint32 {
	if at, ok := m.find(after); ok {
		return at
	}
	at := uint32(len(m.table))
	m.addRow()
	key := hash(m.next, after)
	setStart := uint32(len(m.sets))
	m.sets = append(m.sets, m.next...)
	m.states = append(m.states, state{
		setStart: setStart,
		setEnd:   uint32(len(m.sets)),
		sameHash: m.byHash[key],
		context:  after,
	})
	m.byHash[key] = at
	return at
}

// hash is FNV-1a over whole instruction indexes.
func hash(set []uint32, after context) uint64 {
	const (
		offset = 14695981039346656037
		prime  = 1099511628211
	)
	h := (uint64(offset) ^ uint64(after)) * prime
	for _, pc := range set {
		h = (h ^ uint64(pc)) * prime
	}
	return h
}
