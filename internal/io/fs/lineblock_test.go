package fs

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"slices"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	"github.com/mimecast/dtail/internal/lcontext"
	"github.com/mimecast/dtail/internal/regex"
)

// randomReader returns its text in reads of random length.
type randomReader struct {
	text   string
	random *rand.Rand
}

func (r *randomReader) Read(p []byte) (int, error) {
	if r.text == "" {
		return 0, io.EOF
	}
	n := copy(p[:min(len(p), r.random.Intn(20))], r.text)
	r.text = r.text[n:]
	return n, nil
}

// expectedRead filters text line by line, as the reads did before they
// searched whole blocks.
func expectedRead(ltx lcontext.LContext, re regex.Regex, text string, limit int) *captureProcessor {
	processor := &captureProcessor{}
	filter := newFilteringProcessor(ltx, processor, re, &stats{}, "glob")
	for data := []byte(text); len(data) > 0; {
		advance, token, _ := SplitLine(data, true, limit)
		if err := filter.processLine(token); err != nil {
			break
		}
		data = data[advance:]
	}
	return processor
}

func TestSnapshotReadFiltersBlocksLikeLines(t *testing.T) {
	t.Parallel()

	random := rand.New(rand.NewSource(1))
	parts := []string{"a", "b", "ERROR", "WARN", " x", "é", "\xff", "\r\n", "\n", "\n", "\n", "\n\n", "0123456789"}
	contexts := []lcontext.LContext{
		{}, {MaxCount: 2}, {AfterContext: 1}, {BeforeContext: 2}, {BeforeContext: 1, AfterContext: 1, MaxCount: 3},
	}
	var regexes []regex.Regex
	for _, pattern := range []string{"", "a", "ERROR", "^$", "ERROR|WARN$", "^a", "nowhere", "(?i)error x", "\n"} {
		for _, flag := range []regex.Flag{regex.Default, regex.Invert} {
			regexes = append(regexes, mustFlaggedRegex(t, pattern, flag))
		}
	}

	for range 400 {
		var text strings.Builder
		for range random.Intn(60) {
			text.WriteString(parts[random.Intn(len(parts))])
		}
		limit := []int{1, 4, 7, 12, 64, defaultMaxLineLength}[random.Intn(6)]
		ltx := contexts[random.Intn(len(contexts))]
		for _, re := range regexes {
			file := ReadFile{logger: testLogger, globID: "glob", maxLineLength: limit}
			got := &captureProcessor{}
			source := &randomReader{text: text.String(), random: random}
			if err := file.readWithProcessorOptimized(context.Background(), nil, bufio.NewReaderSize(source, 16), nil,
				file.newFilteringProcessor(ltx, got, re)); err != nil {
				t.Fatal(err)
			}
			want := expectedRead(ltx, re, text.String(), limit)
			if !slices.Equal(got.lines, want.lines) || !slices.Equal(got.lineNums, want.lineNums) {
				t.Fatalf("%v with %+v and limit %d of %q:\ngot  %q %d\nwant %q %d", re, ltx, limit, text.String(),
					got.lines, got.lineNums, want.lines, want.lineNums)
			}
		}
	}
}

// Lines longer than the block size, up to the limit, grow the buffer.
func TestSnapshotReadOfLinesAroundTheBlockSize(t *testing.T) {
	t.Parallel()

	var text strings.Builder
	for _, length := range []int{0, lineBlockSize - 2, 5, lineBlockSize - 1, lineBlockSize, lineBlockSize + 1, 0,
		2*lineBlockSize - 1, 3 * lineBlockSize, 7} {
		text.WriteString(strings.Repeat("x", length) + "\n")
	}
	text.WriteString("end")
	for _, limit := range []int{lineBlockSize - 1, lineBlockSize, 2 * lineBlockSize, defaultMaxLineLength} {
		file := ReadFile{logger: testLogger, globID: "glob", maxLineLength: limit}
		got := &captureProcessor{}
		if err := file.readWithProcessorOptimized(context.Background(), nil,
			bufio.NewReader(strings.NewReader(text.String())), nil,
			file.newFilteringProcessor(lcontext.LContext{}, got, regex.NewNoop())); err != nil {
			t.Fatal(err)
		}
		want := expectedRead(lcontext.LContext{}, regex.NewNoop(), text.String(), limit)
		if !slices.Equal(got.lines, want.lines) || !slices.Equal(got.lineNums, want.lineNums) {
			t.Fatalf("limit %d: got %d lines, want %d, or they differ", limit, len(got.lines), len(want.lines))
		}
	}
}

func TestLineBlockReaderErrors(t *testing.T) {
	t.Parallel()

	failure := errors.New("disk failure")
	wrapped := fmt.Errorf("wrapped: %w", io.EOF)
	tests := []struct {
		name   string
		source io.Reader
		want   error
	}{
		{"end of file", strings.NewReader("a\nb"), nil},
		{"end of file with the data", iotest.DataErrReader(strings.NewReader("a\nb")), nil},
		{"failure", io.MultiReader(strings.NewReader("a\nb"), iotest.ErrReader(failure)), failure},
		{"wrapped end of file", io.MultiReader(strings.NewReader("a\nb"), iotest.ErrReader(wrapped)), wrapped},
		{"no progress", io.MultiReader(strings.NewReader("a\nb"), emptyReader{}), io.ErrNoProgress},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			file := ReadFile{logger: testLogger, globID: "glob"}
			processor := &captureProcessor{}
			err := file.readWithProcessorOptimized(context.Background(), nil, bufio.NewReader(tt.source), nil,
				file.newFilteringProcessor(lcontext.LContext{}, processor, regex.NewNoop()))
			if err != tt.want { //nolint:errorlint // The very error of the source is wanted.
				t.Fatalf("error = %v, want %v", err, tt.want)
			}
			if want := []string{"a\n", "b"}; !slices.Equal(processor.lines, want) {
				t.Fatalf("lines = %q, want %q", processor.lines, want)
			}
		})
	}
}

type emptyReader struct{}

func (emptyReader) Read([]byte) (int, error) { return 0, nil }

type lineChannelProcessor struct{ lines chan string }

func (p lineChannelProcessor) ProcessLine(line *bytes.Buffer, _ uint64, _ string) error {
	p.lines <- line.String()
	return nil
}
func (p lineChannelProcessor) Flush() error { return nil }
func (p lineChannelProcessor) Close() error { return nil }

// The lines of a pipe arrive as soon as they are written, not only once a
// block is full.
func TestSnapshotReadDoesNotWaitForAFullBlock(t *testing.T) {
	t.Parallel()

	source, writer := io.Pipe()
	defer func() { _ = writer.Close() }()
	processor := lineChannelProcessor{lines: make(chan string, 10)}
	done := make(chan error, 1)
	go func() {
		file := ReadFile{logger: testLogger, globID: "glob"}
		done <- file.readWithProcessorOptimized(context.Background(), nil, bufio.NewReader(source), nil,
			file.newFilteringProcessor(lcontext.LContext{}, processor, mustFlaggedRegex(t, "a", regex.Default)))
	}()
	for _, step := range []struct{ write, want string }{{"b\na1\na", "a1\n"}, {"2\nb\n", "a2\n"}} {
		if _, err := io.WriteString(writer, step.write); err != nil {
			t.Fatal(err)
		}
		select {
		case got := <-processor.lines:
			if got != step.want {
				t.Fatalf("got line %q, want %q", got, step.want)
			}
		case <-time.After(10 * time.Second):
			t.Fatalf("line %q did not arrive", step.want)
		}
	}
	_ = writer.Close()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// A canceled read stops at the next line, not at the end of the block.
func TestSnapshotReadStopsWithinABlockWhenCanceled(t *testing.T) {
	t.Parallel()

	for _, ltx := range []lcontext.LContext{{}, {AfterContext: 1}} {
		ctx, cancel := context.WithCancel(context.Background())
		processor := &cancelingProcessor{cancel: cancel}
		file := ReadFile{logger: testLogger, globID: "glob"}
		if err := file.readWithProcessorOptimized(ctx, nil, bufio.NewReader(strings.NewReader("a\na\na\na\n")), nil,
			file.newFilteringProcessor(ltx, processor, regex.NewNoop())); err != nil {
			t.Fatal(err)
		}
		if len(processor.lines) != 1 {
			t.Fatalf("got %d lines after the cancellation, want 1", len(processor.lines))
		}
	}
}

type cancelingProcessor struct {
	captureProcessor
	cancel context.CancelFunc
}

func (p *cancelingProcessor) ProcessLine(line *bytes.Buffer, lineNum uint64, sourceID string) error {
	p.cancel()
	return p.captureProcessor.ProcessLine(line, lineNum, sourceID)
}

func TestProcessBlockDoesNotAllocate(t *testing.T) {
	block := []byte(strings.Repeat("INFO nothing\nERROR database\nWARN x\n", 50))
	// The other patterns take a matcher from a pool, which the race detector
	// makes drop some.
	for _, pattern := range []string{"ERROR", ""} {
		for _, flag := range []regex.Flag{regex.Default, regex.Invert} {
			filter := newFilteringProcessor(lcontext.LContext{}, &discardRawProcessor{},
				mustFlaggedRegex(t, pattern, flag), &stats{}, "glob")
			process := func() {
				if err := filter.processBlock(context.Background(), block); err != nil {
					t.Fatal(err)
				}
			}
			process()
			if allocs := testing.AllocsPerRun(100, process); allocs != 0 {
				t.Errorf("%q made %v allocations per block, want 0", pattern, allocs)
			}
		}
	}
}
