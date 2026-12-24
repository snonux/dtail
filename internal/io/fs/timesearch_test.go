package fs

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/mimecast/dtail/internal/lcontext"
	"github.com/mimecast/dtail/internal/logtime"
	"github.com/mimecast/dtail/internal/omode"
	"github.com/mimecast/dtail/internal/regex"
)

var timeTestStart = time.Date(2026, 12, 23, 8, 0, 0, 0, time.UTC)

// timedLine is a line of a test log. Without a time it belongs to the line
// before.
type timedLine struct {
	text  string
	at    time.Time
	timed bool
}

// randomLog returns lines over about eight hours, out of order by up to
// disorder.
func randomLog(random *rand.Rand, count int, disorder time.Duration) []timedLine {
	lines := make([]timedLine, 0, count)
	at := timeTestStart
	for i := range count {
		if i > 0 && random.Intn(8) == 0 {
			lines = append(lines, timedLine{text: fmt.Sprintf("\tat frame %d", i)})
			continue
		}
		at = at.Add(time.Duration(random.Int63n(int64(16 * time.Hour / time.Duration(count)))))
		written := at.Add(-time.Duration(random.Int63n(int64(disorder) + 1)))
		text := fmt.Sprintf("%s INFO %d %s", written.Format("2006-01-02 15:04:05.000"), i,
			strings.Repeat("x", random.Intn(200)))
		if random.Intn(500) == 0 {
			text += strings.Repeat("long ", 10000)
		}
		lines = append(lines, timedLine{text: text, at: written.Truncate(time.Second), timed: true})
	}
	return lines
}

func joinLines(lines []timedLine) string {
	var text strings.Builder
	for _, line := range lines {
		text.WriteString(line.text)
		text.WriteByte('\n')
	}
	return text.String()
}

func inWindow(lines []timedLine, window logtime.Window) string {
	var text strings.Builder
	selected := false
	for _, line := range lines {
		if line.timed {
			selected = window.Contains(logtime.CivilOf(line.at))
		}
		if selected {
			text.WriteString(line.text)
			text.WriteByte('\n')
		}
	}
	return text.String()
}

func timeWindow(t *testing.T, text string) logtime.Window {
	t.Helper()
	timeRange, err := logtime.ParseRange(text)
	if err != nil {
		t.Fatal(err)
	}
	return timeRange.Resolve(timeTestStart)
}

type timeReadOptions struct {
	ltx           lcontext.LContext
	regex         string
	progress      ByteCounter
	maxLineLength int
}

func readWindow(path string, window logtime.Window, options timeReadOptions, processor interface {
	ProcessLine(*bytes.Buffer, uint64, string) error
	Flush() error
	Close() error
}) error {
	re := regex.NewNoop()
	if options.regex != "" {
		var err error
		if re, err = regex.New(options.regex, regex.Default); err != nil {
			return err
		}
	}
	reader := mustNewReadFile(ReadOptions{
		Mode:           omode.GrepClient,
		FilePath:       path,
		GlobID:         "glob",
		Time:           &TimeSelection{Window: window},
		Progress:       options.progress,
		MaxLineLength:  options.maxLineLength,
		ServerMessages: make(chan string, 1000),
	})
	return reader.Start(context.Background(), options.ltx, processor, re)
}

func TestTimeRangeMatchesFullScan(t *testing.T) {
	t.Parallel()
	for seed := range int64(12) {
		t.Run(fmt.Sprintf("seed %d", seed), func(t *testing.T) {
			t.Parallel()
			random := rand.New(rand.NewSource(seed))
			lines := randomLog(random, []int{1, 50, 3000, 20000}[seed%4], []time.Duration{0, 5 * time.Second, time.Minute}[seed%3])
			text := joinLines(lines)
			if seed%2 == 0 {
				text = strings.TrimSuffix(text, "\n")
			}
			plain := writeProcessorTestFile(t, text)
			compressed := plain + ".gz"
			writeGzip(t, compressed, text)

			for range 12 {
				from := timeTestStart.Add(time.Duration(random.Int63n(int64(10*time.Hour))) - time.Hour)
				to := from.Add(time.Duration(random.Int63n(int64(2 * time.Hour))))
				spec := from.Format(time.DateTime) + ".." + to.Format(time.DateTime)
				switch random.Intn(5) {
				case 0:
					spec = from.Format(time.DateTime) + ".."
				case 1:
					spec = ".." + to.Format(time.DateTime)
				}
				window := timeWindow(t, spec)
				// The last line may lack its newline.
				want := strings.TrimSuffix(inWindow(lines, window), "\n")
				for _, path := range []string{plain, compressed} {
					// Lines longer than 10,000 bytes are cut into parts.
					processor := &captureProcessor{}
					if err := readWindow(path, window, timeReadOptions{maxLineLength: 10000}, processor); err != nil {
						t.Fatalf("%s in %s: %v", spec, filepath.Base(path), err)
					}
					if got := strings.TrimSuffix(strings.Join(processor.lines, ""), "\n"); got != want {
						t.Fatalf("%s in %s: got %d bytes, want %d", spec, filepath.Base(path), len(got), len(want))
					}
					for i, number := range processor.lineNums {
						if number != uint64(i+1) {
							t.Fatalf("%s: line %d has the number %d", spec, i+1, number)
						}
					}
				}
			}
		})
	}
}

func writeGzip(t *testing.T, path, text string) {
	t.Helper()
	var data bytes.Buffer
	writer := gzip.NewWriter(&data)
	if _, err := io.WriteString(writer, text); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
}

// rangeCounter records which part of a file is read.
type rangeCounter struct {
	recordingCounter
	part ByteRange
}

func (c *rangeCounter) Selected(part ByteRange) { c.part = part }

func TestTimeRangeReadsPartOfFile(t *testing.T) {
	t.Parallel()
	text := joinLines(randomLog(rand.New(rand.NewSource(1)), 50000, 0))
	path := writeProcessorTestFile(t, text)

	counter := &rangeCounter{}
	if err := readWindow(path, timeWindow(t, "12:30"), timeReadOptions{progress: counter}, &captureProcessor{}); err != nil {
		t.Fatal(err)
	}
	if counter.counts == 0 || counter.counts > int64(len(text)/10) {
		t.Errorf("read %d of %d bytes for one minute of eight hours", counter.counts, len(text))
	}
	if got := counter.part.End - counter.part.Start; got != counter.counts {
		t.Errorf("announced %d bytes, read %d", got, counter.counts)
	}

	counter = &rangeCounter{}
	if err := readWindow(path, timeWindow(t, "12:30.."), timeReadOptions{progress: counter}, &captureProcessor{}); err != nil {
		t.Fatal(err)
	}
	if counter.part.End != -1 || int64(len(text))-counter.part.Start != counter.counts {
		t.Errorf("part %+v, read %d of %d bytes", counter.part, counter.counts, len(text))
	}
}

func TestTimeRangeWithRegexContextAndMax(t *testing.T) {
	t.Parallel()
	path := writeProcessorTestFile(t, strings.Join([]string{
		"2026-12-23 12:29:59 hit early",
		"2026-12-23 12:30:00 a",
		"2026-12-23 12:30:10 hit 1",
		"\tframe",
		"2026-12-23 12:30:20 b",
		"2026-12-23 12:30:59 hit 2",
		"2026-12-23 12:31:00 late",
		"",
	}, "\n"))
	for _, tc := range []struct {
		ltx  lcontext.LContext
		want []string
		nums []uint64
	}{
		{lcontext.LContext{}, []string{"2026-12-23 12:30:10 hit 1\n", "2026-12-23 12:30:59 hit 2\n"}, []uint64{2, 5}},
		{lcontext.LContext{MaxCount: 1}, []string{"2026-12-23 12:30:10 hit 1\n"}, []uint64{2}},
		{lcontext.LContext{AfterContext: 1}, []string{"2026-12-23 12:30:10 hit 1\n", "\tframe\n",
			"2026-12-23 12:30:59 hit 2\n"}, []uint64{2, 3, 5}},
	} {
		processor := &captureProcessor{}
		if err := readWindow(path, timeWindow(t, "12:30"), timeReadOptions{ltx: tc.ltx, regex: "hit"}, processor); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(processor.lines, tc.want) || !reflect.DeepEqual(processor.lineNums, tc.nums) {
			t.Errorf("%+v: got %q %v, want %q %v", tc.ltx, processor.lines, processor.lineNums, tc.want, tc.nums)
		}
	}
}

func TestTimeRangeUnorderedFileIsReadWhole(t *testing.T) {
	t.Parallel()
	// Two logs one after the other, the later one first.
	lines := randomLog(rand.New(rand.NewSource(1)), 20000, 0)
	lines = append(lines[10000:], lines[:10000]...)
	path := writeProcessorTestFile(t, joinLines(lines))
	for _, spec := range []string{"08:30..08:40", "11:00..13:00", "15:00.."} {
		processor := &captureProcessor{}
		if err := readWindow(path, timeWindow(t, spec), timeReadOptions{}, processor); err != nil {
			t.Fatal(err)
		}
		if got, want := strings.Join(processor.lines, ""), inWindow(lines, timeWindow(t, spec)); got != want {
			t.Errorf("%s: got %d bytes, want %d", spec, len(got), len(want))
		}
	}
}

func TestTimeRangeWithoutTimestamps(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		text string
		want error
	}{
		"text":  {"hello\nworld\n", ErrNoTimestamps},
		"large": {strings.Repeat("hello world, no time here\n", 300000), ErrNoTimestamps},
		"empty": {"", nil},
	} {
		processor := &captureProcessor{}
		err := readWindow(writeProcessorTestFile(t, tc.text), timeWindow(t, "12:30"), timeReadOptions{}, processor)
		if !errors.Is(err, tc.want) || len(processor.lines) != 0 {
			t.Errorf("%s: error %v, %d lines", name, err, len(processor.lines))
		}
	}
}

func TestTimeRangeFromPipe(t *testing.T) {
	t.Parallel()
	lines := randomLog(rand.New(rand.NewSource(1)), 3000, time.Second)
	input, output, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		// The reader may stop early, so a failed write is expected.
		_, _ = io.WriteString(output, joinLines(lines))
		_ = output.Close()
	}()
	window := timeWindow(t, "10:00..10:30")
	reader := mustNewReadFile(ReadOptions{Mode: omode.CatClient, GlobID: "-", Time: &TimeSelection{Window: window}})
	reader.pipeInput = input
	processor := &captureProcessor{}
	if err := reader.Start(context.Background(), lcontext.LContext{}, processor, regex.NewNoop()); err != nil {
		t.Fatal(err)
	}
	if got, want := strings.Join(processor.lines, ""), inWindow(lines, window); got != want {
		t.Errorf("got %d bytes, want %d", len(got), len(want))
	}
}

// headerProcessor is a captureProcessor that needs the header.
type headerProcessor struct{ captureProcessor }

func (*headerProcessor) ReadsHeader() bool { return true }

func TestTimeRangePassesHeader(t *testing.T) {
	t.Parallel()
	const header = "time,level,text\n"
	lines := randomLog(rand.New(rand.NewSource(1)), 20000, 0)
	path := writeProcessorTestFile(t, header+joinLines(lines))
	compressed := path + ".gz"
	writeGzip(t, compressed, header+joinLines(lines))
	for _, path := range []string{path, compressed} {
		for _, spec := range []string{"12:30", "00:00..23:59", "06:00"} {
			processor := &headerProcessor{}
			if err := readWindow(path, timeWindow(t, spec), timeReadOptions{}, processor); err != nil {
				t.Fatal(err)
			}
			if got, want := strings.Join(processor.lines, ""), header+inWindow(lines, timeWindow(t, spec)); got != want {
				t.Errorf("%s in %s: got %d bytes, want %d", spec, filepath.Base(path), len(got), len(want))
			}
		}
	}
}

// TestTimeRangePassesHeaderAfterBlankLines checks that blank lines in front of
// a header do not count as the header, neither when the whole file is filtered
// (small and compressed files) nor when only a part of it is searched for.
func TestTimeRangePassesHeaderAfterBlankLines(t *testing.T) {
	t.Parallel()
	const header = "time,level,text\n"
	for name, tc := range map[string]struct {
		prefix, header string
		count          int
		// maxLineLength of 0 is the default.
		maxLineLength int
		wantPart      bool
	}{
		"small":           {prefix: "\n", header: header, count: 50},
		"small crlf":      {prefix: "\r\n\n", header: "time,level,text\r\n", count: 50},
		"large":           {prefix: "\n", header: header, count: 20000, wantPart: true},
		"large crlf":      {prefix: "\r\n\n\r\n", header: "time,level,text\r\n", count: 20000, wantPart: true},
		"large many":      {prefix: strings.Repeat("\n", 20000), header: header, count: 20000, maxLineLength: 10000},
		"large long name": {prefix: "\n", header: strings.Repeat("n", 15000) + "\n", count: 20000, maxLineLength: 10000},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			lines := randomLog(rand.New(rand.NewSource(1)), tc.count, 0)
			text := tc.prefix + tc.header + joinLines(lines)
			plain := writeProcessorTestFile(t, text)
			compressed := plain + ".gz"
			writeGzip(t, compressed, text)
			for _, path := range []string{plain, compressed} {
				for _, spec := range []string{"12:30", "2026-12-23..2026-12-24", "06:00"} {
					processor, counter := &headerProcessor{}, &rangeCounter{}
					options := timeReadOptions{progress: counter, maxLineLength: tc.maxLineLength}
					if err := readWindow(path, timeWindow(t, spec), options, processor); err != nil {
						t.Fatal(err)
					}
					want := tc.prefix + tc.header + inWindow(lines, timeWindow(t, spec))
					if got := strings.Join(processor.lines, ""); got != want {
						t.Errorf("%s in %s: got %d bytes starting with %.30q, want %d starting with %.30q",
							spec, filepath.Base(path), len(got), got, len(want), want)
					}
					if searched := counter.part != (ByteRange{}); searched != (tc.wantPart && path == plain) {
						t.Errorf("%s in %s: searched a part: %v", spec, filepath.Base(path), searched)
					}
				}
			}
		})
	}
}

// TestTimeRangeHeaderIsOnlyFirstNonBlankLine checks what must not be passed on
// as a header.
func TestTimeRangeHeaderIsOnlyFirstNonBlankLine(t *testing.T) {
	t.Parallel()
	const late, hit = "2026-12-23 13:00:00,late\n", "2026-12-23 12:30:00,hit\n"
	for name, tc := range map[string]struct{ text, want string }{
		"second line without time": {"\ntime,text\nuntimed\n" + hit + late, "\ntime,text\n" + hit},
		"blank line after header":  {"\ntime,text\n\n" + hit + late, "\ntime,text\n" + hit},
		"line of spaces":           {"  \ntime,text\n" + hit + late, "  \n" + hit},
		"line of a CR":             {"\r\r\ntime,text\n" + hit + late, "\r\r\n" + hit},
		"timed first line":         {"\n" + late + late + hit, "\n" + late + hit},
	} {
		processor := &headerProcessor{}
		if err := readWindow(writeProcessorTestFile(t, tc.text), timeWindow(t, "12:30"), timeReadOptions{}, processor); err != nil {
			t.Fatal(err)
		}
		if got := strings.Join(processor.lines, ""); got != tc.want {
			t.Errorf("%s: got %q, want %q", name, got, tc.want)
		}
	}

	// Without a header reader, leading lines without a time are left out.
	processor := &captureProcessor{}
	path := writeProcessorTestFile(t, "\ntime,text\n"+hit+late)
	if err := readWindow(path, timeWindow(t, "12:30"), timeReadOptions{}, processor); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(processor.lines, ""); got != hit {
		t.Errorf("without header: got %q, want %q", got, hit)
	}
}

func TestTimeRangeOptionConflicts(t *testing.T) {
	t.Parallel()
	selection := &TimeSelection{}
	for _, options := range []ReadOptions{
		{Mode: omode.TailClient, FilePath: "x", Time: selection},
		{Mode: omode.CatClient, FilePath: "x", Time: selection, SeekEOF: true},
	} {
		if _, err := NewReadFile(options); err == nil {
			t.Errorf("NewReadFile(%+v) succeeded", options)
		}
	}
}

// readAtCounter counts the bytes a search reads.
type readAtCounter struct {
	io.ReaderAt
	bytes int64
}

func (c *readAtCounter) ReadAt(p []byte, offset int64) (int, error) {
	n, err := c.ReaderAt.ReadAt(p, offset)
	c.bytes += int64(n)
	return n, err
}

func TestTimeSearchReadsLittle(t *testing.T) {
	t.Parallel()
	text := []byte(joinLines(randomLog(rand.New(rand.NewSource(1)), 100000, 0)))
	file := &readAtCounter{ReaderAt: bytes.NewReader(text)}
	detector := logtime.NewDetector(nil, 0)
	detector.Detect(text[:timeSampleSize])
	start, end, err := newTimeSearch(file, int64(len(text)), detector, timeWindow(t, "12:30")).find(context.Background(), 0)
	if err != nil {
		t.Fatal(err)
	}
	if start == 0 || end <= start || end == int64(len(text)) {
		t.Errorf("found %d to %d of %d bytes", start, end, len(text))
	}
	if limit := int64(40 * timeSearchBufferSize); file.bytes > limit {
		t.Errorf("the search read %d bytes, want at most %d", file.bytes, limit)
	}
}
