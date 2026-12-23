package logtime

import "bytes"

// Detector finds out which timestamp format a log uses and reads the
// timestamps of its lines. It serves one log and is not safe for concurrent
// use.
type Detector struct {
	custom []Layout
	ref    reference
	layout *Layout
	// limit is how far into a line its timestamp may start.
	limit int
}

// NewDetector returns a detector that prefers the custom formats to the
// built-in ones. Timestamps without a year are taken to be of the last twelve
// months before reference, which should be the time the log was last written.
func NewDetector(custom []Layout, reference Civil) *Detector {
	return &Detector{custom: custom, ref: newReference(reference)}
}

// Detected reports whether the format of the log is known.
func (d *Detector) Detected() bool { return d.layout != nil }

// Detect looks for timestamps in sample, some lines of the log, and settles on
// the format that most of them have, if any. The earlier format wins a tie.
//
// When most timestamps are at the start of their line, only those count from
// then on: a date further into a line, such as one in the text of a stack
// trace, is not the time of the line.
func (d *Detector) Detect(sample []byte) bool {
	best := 0
	for _, layouts := range [...][]Layout{d.custom, builtinLayouts} {
		for i := range layouts {
			count, atStart := layouts[i].count(sample, &d.ref)
			if count <= best {
				continue
			}
			best, d.layout, d.limit = count, &layouts[i], maxSearchLength
			if 2*atStart > count {
				d.limit = maxLeadingLength
			}
		}
	}
	return best > 0
}

// count returns how many lines of sample have a timestamp of the layout, and
// how many of them have it at their start.
func (l *Layout) count(sample []byte, ref *reference) (count, atStart int) {
	for len(sample) > 0 {
		line := sample
		if end := bytes.IndexByte(sample, '\n'); end >= 0 {
			line, sample = sample[:end], sample[end+1:]
		} else {
			sample = nil
		}
		if _, start, ok := l.find(line, maxSearchLength, ref); ok {
			count++
			if start <= maxLeadingLength {
				atStart++
			}
		}
	}
	return count, atStart
}

// Time returns the timestamp of line. It reports false for a line without
// one, and for every line before the format was detected.
func (d *Detector) Time(line []byte) (Civil, bool) {
	if d.layout == nil {
		return 0, false
	}
	at, _, ok := d.layout.find(line, d.limit, &d.ref)
	return at, ok
}
