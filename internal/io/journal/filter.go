//go:build linux

package journal

import (
	"bytes"
	"context"

	"github.com/mimecast/dtail/internal/io/line"
	"github.com/mimecast/dtail/internal/io/pool"
	"github.com/mimecast/dtail/internal/lcontext"
	"github.com/mimecast/dtail/internal/regex"
)

type journalSink interface {
	Emit(context.Context, *bytes.Buffer, uint64, int, string) error
}

type processorSink struct {
	processor line.Processor
}

func (s processorSink) Emit(_ context.Context, rawLine *bytes.Buffer, count uint64,
	_ int, sourceID string) error {

	// Per the line.Processor contract, ownership of rawLine transfers to the
	// processor: it is responsible for recycling the buffer on every return path,
	// success or error (the journal-path processors installed via makeProcessor
	// — DirectLineProcessor and AggregateProcessor — recycle unconditionally
	// before returning a write error, for example). Recycling here
	// on error would return the same buffer to the shared pool a second time; the
	// pool would then hand one object to two Get callers and their concurrent
	// writes would corrupt data and race. So do not recycle rawLine here.
	return s.processor.ProcessLine(rawLine, count, sourceID)
}

type journalFilter struct {
	ltx      lcontext.LContext
	sink     journalSink
	re       regex.Regex
	sourceID string
	// lineCount is the number of the entry being processed.
	lineCount uint64

	before    []bufferedLine
	after     int
	maxCount  int
	maxHit    int
	maxClosed bool
}

type bufferedLine struct {
	content *bytes.Buffer
	count   uint64
}

func newJournalFilter(ltx lcontext.LContext, sink journalSink, re regex.Regex,
	sourceID string) *journalFilter {

	return &journalFilter{
		ltx:      ltx,
		sink:     sink,
		re:       re,
		sourceID: sourceID,
		maxCount: ltx.MaxCount,
	}
}

func (f *journalFilter) Process(ctx context.Context, rawLine *bytes.Buffer) error {
	f.lineCount++
	if !f.ltx.Has() {
		return f.processWithoutContext(ctx, rawLine)
	}
	return f.processWithContext(ctx, rawLine)
}

// matches runs the regex on the entry without its line terminator, as file
// reads do (fs.filteringProcessor.matches): with the LF, "$" and "^$" could
// never match a terminated entry.
func (f *journalFilter) matches(rawLine *bytes.Buffer) bool {
	return f.re.Match(bytes.TrimSuffix(rawLine.Bytes(), []byte{'\n'}))
}

func (f *journalFilter) Close() {
	for _, line := range f.before {
		pool.RecycleBytesBuffer(line.content)
	}
	f.before = nil
}

func (f *journalFilter) processWithoutContext(ctx context.Context, rawLine *bytes.Buffer) error {
	if !f.matches(rawLine) {
		pool.RecycleBytesBuffer(rawLine)
		return nil
	}

	return f.sink.Emit(ctx, rawLine, f.lineCount, 100, f.sourceID)
}

func (f *journalFilter) processWithContext(ctx context.Context, rawLine *bytes.Buffer) error {
	if !f.matches(rawLine) {
		return f.processContextMiss(ctx, rawLine)
	}

	if f.maxClosed {
		pool.RecycleBytesBuffer(rawLine)
		return errStopReading
	}

	if err := f.emitBefore(ctx); err != nil {
		pool.RecycleBytesBuffer(rawLine)
		return err
	}
	if err := f.sink.Emit(ctx, rawLine, f.lineCount, 100, f.sourceID); err != nil {
		return err
	}

	if f.maxCount > 0 {
		f.maxHit++
		if f.maxHit >= f.maxCount {
			if f.ltx.AfterContext == 0 {
				return errStopReading
			}
			f.maxClosed = true
		}
	}
	if f.ltx.AfterContext > 0 {
		f.after = f.ltx.AfterContext
	}
	return nil
}

func (f *journalFilter) processContextMiss(ctx context.Context, rawLine *bytes.Buffer) error {
	if f.maxClosed && f.after == 0 {
		pool.RecycleBytesBuffer(rawLine)
		return errStopReading
	}
	if f.after > 0 {
		f.after--
		err := f.sink.Emit(ctx, rawLine, f.lineCount, 100, f.sourceID)
		if err == nil && f.maxClosed && f.after == 0 {
			return errStopReading
		}
		return err
	}
	if f.ltx.BeforeContext > 0 {
		f.rememberBefore(rawLine)
		return nil
	}

	pool.RecycleBytesBuffer(rawLine)
	return nil
}

func (f *journalFilter) rememberBefore(rawLine *bytes.Buffer) {
	if len(f.before) >= f.ltx.BeforeContext {
		pool.RecycleBytesBuffer(f.before[0].content)
		copy(f.before, f.before[1:])
		f.before = f.before[:len(f.before)-1]
	}
	f.before = append(f.before, bufferedLine{
		content: rawLine,
		count:   f.lineCount,
	})
}

func (f *journalFilter) emitBefore(ctx context.Context) error {
	for i, line := range f.before {
		if err := f.sink.Emit(ctx, line.content, line.count, 100, f.sourceID); err != nil {
			f.discardBeforeFrom(i + 1)
			return err
		}
	}
	f.before = f.before[:0]
	return nil
}

func (f *journalFilter) discardBeforeFrom(index int) {
	for _, line := range f.before[index:] {
		pool.RecycleBytesBuffer(line.content)
	}
	f.before = f.before[:0]
}
