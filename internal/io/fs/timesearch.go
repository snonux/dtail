package fs

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"time"

	"github.com/mimecast/dtail/internal/logtime"
)

const (
	// timeSampleSize is how much of a file's start tells its timestamp format.
	timeSampleSize = 64 * 1024
	// timeSearchGap is how close the binary search gets to a border of the
	// time range. What it leaves is read, as every line is checked anyway.
	timeSearchGap = 64 * 1024
	// timeSearchBufferSize is how much the binary search reads at once. It
	// has to hold the part of a line that can have its timestamp.
	timeSearchBufferSize = 16 * 1024
	// timeOrderSamples is how many places of a file are compared to find out
	// that it is not in the order of time.
	timeOrderSamples = 8
)

// errTimeUnordered reports that the lines of a file are further out of order
// than the margin of the time window allows for.
var errTimeUnordered = errors.New("log lines are not in the order of time")

// timeSearch finds the part of a file that can have lines of a time window,
// reading only a few places of it.
type timeSearch struct {
	file     io.ReaderAt
	size     int64
	detector *logtime.Detector
	window   logtime.Window
	reader   *bufio.Reader
}

func newTimeSearch(file io.ReaderAt, size int64, detector *logtime.Detector, window logtime.Window) *timeSearch {
	return &timeSearch{
		file:     file,
		size:     size,
		detector: detector,
		window:   window,
		reader:   bufio.NewReaderSize(nil, timeSearchBufferSize),
	}
}

// find returns the part of the file from base, the start of a line, on that
// has all lines of the window. Both ends are starts of lines (or the end of
// the file). A line without a timestamp belongs to the last line with one.
//
// Lines may be out of order by the margin. The search therefore looks for the
// borders of the window extended by the margin: when a line is earlier than
// the start by more than the margin, no line before it can be in the window,
// and correspondingly for the end. The part found so has lines that are not in
// the window, which the caller has to leave out.
func (s *timeSearch) find(ctx context.Context, base int64) (start, end int64, err error) {
	if err = s.checkOrder(ctx, base); err != nil {
		return 0, 0, err
	}
	start, end = base, s.size
	if s.window.HasFrom() {
		if start, _, err = s.border(ctx, base, s.window.From-s.window.Margin); err != nil {
			return 0, 0, err
		}
	}
	if s.window.HasTo() {
		if _, end, err = s.border(ctx, start, s.window.To+s.window.Margin+1); err != nil {
			return 0, 0, err
		}
	}
	return start, end, nil
}

// checkOrder compares the times at some places of the file.
func (s *timeSearch) checkOrder(ctx context.Context, base int64) error {
	latest := logtime.Civil(math.MinInt64)
	for i := range int64(timeOrderSamples) {
		_, at, ok, err := s.next(ctx, base, base+(s.size-base)/timeOrderSamples*i, s.size)
		if err != nil {
			return err
		}
		if !ok {
			return nil
		}
		if at < latest-s.window.Margin && latest != math.MinInt64 {
			return errTimeUnordered
		}
		latest = max(latest, at)
	}
	return nil
}

// border returns the starts of two lines with timestamps close to each other,
// the first of a line before at and the second of one at or after at. They are
// base and the end of the file when there is no such line.
func (s *timeSearch) border(ctx context.Context, base int64, at logtime.Civil) (before, after int64, err error) {
	before, after = base, s.size
	// No line with a timestamp starts between searched and after.
	searched := after
	latestBefore, earliestAfter := logtime.Civil(math.MinInt64/2), logtime.Civil(math.MaxInt64/2)
	for searched-before > timeSearchGap {
		middle := before + (searched-before)/2
		start, got, ok, err := s.next(ctx, base, middle, searched)
		if err != nil {
			return 0, 0, err
		}
		switch {
		case !ok:
			searched = middle
			continue
		case got < latestBefore-s.window.Margin || got > earliestAfter+s.window.Margin:
			return 0, 0, errTimeUnordered
		case got < at:
			before = start
			latestBefore = max(latestBefore, got)
		default:
			searched, after = middle, start
			earliestAfter = min(earliestAfter, got)
		}
	}
	return before, after, nil
}

// next returns the first line with a timestamp that starts at or after offset
// and before limit. base is known to be the start of a line.
func (s *timeSearch) next(ctx context.Context, base, offset, limit int64) (start int64, at logtime.Civil, ok bool, err error) {
	position := offset
	if offset > base {
		// The byte before tells whether a line starts at offset.
		position--
	}
	s.reader.Reset(io.NewSectionReader(s.file, position, s.size-position))
	if offset > base {
		length, err := s.skipLine()
		if err != nil {
			return 0, 0, false, err
		}
		position += length
	}

	for position < limit {
		if ctx.Err() != nil {
			return 0, 0, false, ctx.Err()
		}
		line, err := s.reader.ReadSlice('\n')
		at, ok := s.detector.Time(line)
		if ok {
			return position, at, true, nil
		}
		position += int64(len(line))
		switch {
		case errors.Is(err, bufio.ErrBufferFull):
			length, skipErr := s.skipLine()
			if skipErr != nil {
				return 0, 0, false, skipErr
			}
			position += length
		case errors.Is(err, io.EOF):
			return 0, 0, false, nil
		case err != nil:
			return 0, 0, false, err
		}
	}
	return 0, 0, false, nil
}

// skipLine reads the rest of a line and returns its length.
func (s *timeSearch) skipLine() (length int64, err error) {
	for {
		part, err := s.reader.ReadSlice('\n')
		length += int64(len(part))
		switch {
		case err == nil, errors.Is(err, io.EOF):
			return length, nil
		case !errors.Is(err, bufio.ErrBufferFull):
			return length, err
		}
	}
}

// sampleTimeFormat reads the start of the file to detect its timestamp format.
func sampleTimeFormat(file io.ReaderAt, detector *logtime.Detector) (bool, error) {
	sample := make([]byte, timeSampleSize)
	n, err := file.ReadAt(sample, 0)
	if err != nil && !errors.Is(err, io.EOF) {
		return false, err
	}
	return detector.Detect(sample[:n]), nil
}

// headerLines returns the lines of the file up to its header, the first line
// that is not blank, with their newlines. It reports false when they are longer
// than limit together.
func headerLines(file io.ReaderAt, limit int) ([]byte, bool, error) {
	buf := make([]byte, limit+1)
	n, err := file.ReadAt(buf, 0)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, false, err
	}
	end := 0
	for line := range bytes.Lines(buf[:n]) {
		end += len(line)
		if line[len(line)-1] == '\n' && !isBlankLine(line) {
			return buf[:end], true, nil
		}
	}
	return buf[:n], n <= limit, nil
}

// startTimeSelection returns the filter that selects the lines of the time
// window, or nil without one. For an uncompressed file it moves fd to the part
// of the file that can have such lines and limits the read to it.
func (f *ReadFile) startTimeSelection(ctx context.Context, fd *os.File,
	filter *filteringProcessor) (*timeFilter, error) {

	if f.timeSelection == nil {
		return nil, nil
	}
	written := time.Now()
	var size int64
	if fd != nil {
		info, err := fd.Stat()
		if err != nil {
			return nil, fmt.Errorf("stat %s for time range: %w", f.filePath, err)
		}
		written, size = info.ModTime(), info.Size()
	}
	selection := newTimeFilter(filter, f.timeSelection.Window,
		logtime.NewDetector(f.timeSelection.Layouts, logtime.CivilOf(written)))
	if fd == nil || f.timeLimit == nil || size <= timeSearchGap {
		return selection, nil
	}
	if err := f.seekTimeRange(ctx, fd, size, selection); err != nil {
		return nil, fmt.Errorf("search time range in %s: %w", f.filePath, err)
	}
	return selection, nil
}

// seekTimeRange moves fd to the part of the file with the lines of the window.
// It leaves fd where it is when the search is not possible, so that the whole
// file is read.
func (f *ReadFile) seekTimeRange(ctx context.Context, fd *os.File, size int64, selection *timeFilter) error {
	detected, err := sampleTimeFormat(fd, selection.detector)
	if err != nil || !detected {
		return err
	}
	var header []byte
	if selection.headerPending {
		var ok bool
		if header, ok, err = headerLines(fd, f.lineLimit()); err != nil || !ok {
			return err
		}
	}

	start, end, err := newTimeSearch(fd, size, selection.detector, selection.window).
		find(ctx, int64(len(header)))
	switch {
	case errors.Is(err, errTimeUnordered):
		f.logger.Info(f.filePath, "Reading the whole file for the time range", err)
		selection.readAll = true
		return nil
	case err != nil:
		return err
	}
	for line := range bytes.Lines(header) {
		if err := selection.processPart(line); err != nil {
			return err
		}
	}
	if _, err := fd.Seek(start, io.SeekStart); err != nil {
		return err
	}
	f.logger.Info(f.filePath, "Reading a part of the file for the time range",
		"start", start, "end", end, "size", size)
	selected := ByteRange{Start: start, End: -1}
	if end < size {
		f.timeLimit.N = end - start
		selected.End = end
	}
	if counter, ok := f.progress.(RangeCounter); ok {
		counter.Selected(selected)
	}
	return nil
}
