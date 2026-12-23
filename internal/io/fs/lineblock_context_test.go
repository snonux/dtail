package fs

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"math/rand"
	"slices"
	"strings"
	"testing"

	"github.com/mimecast/dtail/internal/io/pool"
	"github.com/mimecast/dtail/internal/lcontext"
	"github.com/mimecast/dtail/internal/regex"
)

// Every combination of the context options must pass on the same lines with
// the same numbers as filtering line by line, wherever a block ends.
func TestSnapshotReadWithContextFiltersBlocksLikeLines(t *testing.T) {
	t.Parallel()

	var contexts []lcontext.LContext
	for _, before := range []int{0, 1, 2, 5} {
		for _, after := range []int{0, 1, 3} {
			for _, maxCount := range []int{0, 1, 2} {
				contexts = append(contexts, lcontext.LContext{
					BeforeContext: before, AfterContext: after, MaxCount: maxCount,
				})
			}
		}
	}
	regexes := []regex.Regex{
		regex.NewNoop(),
		mustFlaggedRegex(t, "ERROR", regex.Default),
		mustFlaggedRegex(t, "ERROR", regex.Invert),
		mustFlaggedRegex(t, "ERROR [0-9]$|^$", regex.Default),
	}
	random := rand.New(rand.NewSource(3))
	for range 60 {
		var text strings.Builder
		quiet := 1 + random.Intn(20) // about how many lines are between two matches
		for i := range random.Intn(80) {
			switch {
			case random.Intn(quiet) == 0:
				fmt.Fprintf(&text, "ERROR %d\n", i)
			case random.Intn(20) == 0:
				text.WriteString("\n")
			default:
				fmt.Fprintf(&text, "INFO %d\n", i)
			}
		}
		if random.Intn(2) == 0 {
			text.WriteString("ERROR 1")
		}
		limit := []int{4, 16, defaultMaxLineLength}[random.Intn(3)]
		for _, ltx := range contexts {
			for _, re := range regexes {
				want := expectedRead(ltx, re, text.String(), limit)
				for _, source := range []*bufio.Reader{
					bufio.NewReader(strings.NewReader(text.String())),
					bufio.NewReaderSize(&randomReader{text: text.String(), random: random}, 16),
				} {
					file := ReadFile{logger: testLogger, globID: "glob", maxLineLength: limit}
					got := &captureProcessor{}
					if err := file.readWithProcessorOptimized(context.Background(), nil, source, nil,
						file.newFilteringProcessor(ltx, got, re)); err != nil {
						t.Fatal(err)
					}
					if !slices.Equal(got.lines, want.lines) || !slices.Equal(got.lineNums, want.lineNums) {
						t.Fatalf("%v with %+v and limit %d of %q:\ngot  %q %d\nwant %q %d", re, ltx, limit,
							text.String(), got.lines, got.lineNums, want.lines, want.lineNums)
					}
				}
			}
		}
	}
}

// Only the lines that can become before-context are copied.
func TestBeforeContextCopiesOnlyTheLastLines(t *testing.T) {
	recycled := 0
	filter := newFilteringProcessor(lcontext.LContext{BeforeContext: 2}, &discardRawProcessor{},
		mustFlaggedRegex(t, "ERROR", regex.Default), &stats{}, "glob")
	filter.recycle = func(buf *bytes.Buffer) {
		recycled++
		pool.RecycleBytesBuffer(buf)
	}
	block := []byte(strings.Repeat("INFO\n", 1000))
	for range 3 {
		if err := filter.processBlock(context.Background(), block); err != nil {
			t.Fatal(err)
		}
	}
	filter.resetGeneration()
	if recycled != 6 {
		t.Errorf("copied %d lines, want the last 2 of each of the 3 blocks", recycled)
	}
	if got := filter.stats.totalLineCount(); got != 3000 {
		t.Errorf("counted %d lines, want 3000", got)
	}
}

func BenchmarkProcessBlockWithContext(b *testing.B) {
	block := []byte(strings.Repeat(strings.Repeat("INFO request took 12 us\n", 99)+"ERROR 12 ms\n", 100))
	re, err := regex.New("ERROR|WARN", regex.Default)
	if err != nil {
		b.Fatal(err)
	}
	for _, ltx := range []lcontext.LContext{{BeforeContext: 2, AfterContext: 2}, {AfterContext: 2}, {MaxCount: 1 << 40}} {
		b.Run(fmt.Sprintf("%+v", ltx), func(b *testing.B) {
			filter := newFilteringProcessor(ltx, &discardRawProcessor{}, re, &stats{}, "glob")
			b.SetBytes(int64(len(block)))
			for b.Loop() {
				if err := filter.processBlock(context.Background(), block); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
