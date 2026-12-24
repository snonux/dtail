package fs

import (
	"bytes"
	"context"
	"errors"

	"github.com/mimecast/dtail/internal/io/line"
	"github.com/mimecast/dtail/internal/logtime"
)

const (
	// timeDetectSize is how much of a source is searched for a timestamp
	// before the read gives up.
	timeDetectSize = 4 * 1024 * 1024
	// timePassedLines is how many lines in a row must be later than the time
	// window for the read to end. A single one may just have a wrong time.
	timePassedLines = 1000
)

// ErrNoTimestamps reports that no line of a source has a timestamp in a known
// format, so that a time range cannot be selected from it.
var ErrNoTimestamps = errors.New("no log timestamps found")

// errTimePassed ends a read when no more lines of the time window can follow.
var errTimePassed = errors.New("time range passed")

// TimeSelection selects the lines of a time window.
type TimeSelection struct {
	Window logtime.Window
	// Layouts are timestamp formats to try before the built-in ones.
	Layouts []logtime.Layout
}

// timeFilter passes the lines of a time window on to a filteringProcessor,
// which so counts only them. A line without a timestamp belongs to the last
// line with one.
type timeFilter struct {
	filter   *filteringProcessor
	window   logtime.Window
	detector *logtime.Detector
	// selected is whether the last line with a timestamp is in the window.
	selected bool
	// midLine is whether a line longer than the limit is not finished yet.
	midLine bool
	// headerPending is whether the next line that is not blank is a header,
	// which is passed on whatever its time.
	headerPending bool
	// readAll keeps the read from ending early.
	readAll bool
	// passed counts the lines after the window since the last other one.
	passed int
	// undetected is how many bytes were read without finding a timestamp.
	undetected int
}

func newTimeFilter(filter *filteringProcessor, window logtime.Window, detector *logtime.Detector) *timeFilter {
	reader, ok := filter.processor.(line.HeaderReader)
	return &timeFilter{
		filter:        filter,
		window:        window,
		detector:      detector,
		headerPending: ok && reader.ReadsHeader(),
	}
}

// processBlock filters a block of whole lines.
func (t *timeFilter) processBlock(ctx context.Context, block []byte) error {
	if err := t.detect(block); err != nil {
		return err
	}
	// The lines in block[start:end] are selected and not passed on yet.
	start, end := 0, 0
	for end < len(block) {
		next := end + bytes.IndexByte(block[end:], '\n') + 1
		if t.selects(block[end:next]) {
			end = next
			continue
		}
		if start < end {
			if err := t.filter.processBlock(ctx, block[start:end]); err != nil {
				return err
			}
		}
		if t.passed >= timePassedLines && !t.readAll {
			return errTimePassed
		}
		start, end = next, next
	}
	if start == end {
		return nil
	}
	return t.filter.processBlock(ctx, block[start:end])
}

// processPart filters a part of a line longer than the limit, or a single
// line.
func (t *timeFilter) processPart(part []byte) error {
	if !t.midLine {
		if err := t.detect(part); err != nil {
			return err
		}
	}
	if !t.selects(part) {
		return nil
	}
	return t.filter.processLine(part)
}

// detect finds out the timestamp format from lines, if it is not known yet.
func (t *timeFilter) detect(lines []byte) error {
	if t.detector.Detected() || t.detector.Detect(lines) {
		return nil
	}
	if t.undetected += len(lines); t.undetected >= timeDetectSize {
		return ErrNoTimestamps
	}
	return nil
}

// selects reports whether to pass on the next line, or part of a line.
func (t *timeFilter) selects(part []byte) bool {
	continued := t.midLine
	t.midLine = part[len(part)-1] != '\n'
	if t.headerPending {
		// The processor skips blank lines in front of the header. Taking one
		// for the header would drop the real one, which has no timestamp,
		// and make the first selected row the header.
		t.headerPending = t.midLine || !continued && isBlankLine(part)
		return true
	}
	if continued {
		return t.selected
	}
	at, ok := t.detector.Time(part)
	if !ok {
		return t.selected
	}
	t.selected = t.window.Contains(at)
	if at > t.window.To+t.window.Margin {
		t.passed++
	} else {
		t.passed = 0
	}
	return t.selected
}

// isBlankLine reports whether line is only a line terminator. A line of spaces
// is not blank, as it is a csv header of one column.
func isBlankLine(line []byte) bool {
	return len(line) > 0 && len(trimLineTerminator(line)) == 0
}

// finish returns the result of a read that ended with err.
func (t *timeFilter) finish(err error) error {
	switch {
	case errors.Is(err, errTimePassed):
		return nil
	case err == nil && t.undetected > 0 && !t.detector.Detected():
		return ErrNoTimestamps
	default:
		return err
	}
}
