package integrationtests

import (
	"compress/gzip"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// timeRangeFiles are logs of 2026-12-23 with a line every second.
type timeRangeFiles struct {
	dtail, dtailGzip, csv, old, untimed string
}

func newTimeRangeFiles(t *testing.T) timeRangeFiles {
	t.Helper()
	dir := t.TempDir()
	files := timeRangeFiles{
		dtail:     filepath.Join(dir, "day.log"),
		dtailGzip: filepath.Join(dir, "day.log.gz"),
		csv:       filepath.Join(dir, "day.csv"),
		old:       filepath.Join(dir, "day.log.1"),
		untimed:   filepath.Join(dir, "untimed.log"),
	}
	var dtail, csv, old strings.Builder
	csv.WriteString("time,second,padding\n")
	start := time.Date(2026, 12, 23, 0, 0, 0, 0, time.UTC)
	for second := range 24 * 3600 {
		at := start.Add(time.Duration(second) * time.Second)
		// Every tenth line is written two seconds late.
		if second%10 == 0 {
			at = at.Add(-2 * time.Second)
		}
		line := "INFO|%s|1|stats.go:56|8|13|7|0.21|471h0m21s|MAPREDUCE:STATS|second=%d|one=1\n"
		fmt.Fprintf(&dtail, line, at.Format("20060102-150405"), second)
		fmt.Fprintf(&old, line, at.AddDate(0, 0, -1).Format("20060102-150405"), second)
		fmt.Fprintf(&csv, "%s,%d,%s\n", at.Format(time.DateTime), second, strings.Repeat("x", 20))
	}
	for path, text := range map[string]string{
		files.dtail: dtail.String(), files.csv: csv.String(), files.old: old.String(), files.untimed: "no time here\n",
	} {
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	file, err := os.Create(files.dtailGzip)
	if err != nil {
		t.Fatal(err)
	}
	defer closeIgnoringError(file)
	writer := gzip.NewWriter(file)
	if _, err := writer.Write([]byte(dtail.String())); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return files
}

// TestTimeRange checks --time of dgrep, dcat and dmap.
func TestTimeRange(t *testing.T) {
	skipIfNotIntegrationTest(t)
	cleanupTmpFiles(t)
	testLogger := NewTestLogger("TestTimeRange")
	defer writeLogFileIgnoringError(testLogger)
	files := newTimeRangeFiles(t)

	t.Run("Serverless", func(t *testing.T) { runTimeRangeTests(t, testLogger, files, nil) })
	t.Run("ServerMode", func(t *testing.T) {
		server := NewTestServer(t)
		if err := server.Start("error"); err != nil {
			t.Fatalf("start dserver: %v", err)
		}
		runTimeRangeTests(t, testLogger, files, []string{"--servers", server.Address(), "--trustAllHosts"})
	})
}

func runTimeRangeTests(t *testing.T, logger *TestLogger, files timeRangeFiles, serverArgs []string) {
	const (
		halfPast  = "2026-12-23 12:30"
		halfHour  = "2026-12-23 12:30..13:00"
		firstLine = "|second=45001|"
	)
	run := func(t *testing.T, wantStatus int, binary string, args ...string) string {
		t.Helper()
		testCtx, cancel := createTestContextWithTimeout(t)
		defer cancel()
		outFile := filepath.Join(t.TempDir(), "stdout")
		args = append(append([]string{"--cfg", "none", "--noColor"}, serverArgs...), args...)
		status, err := runCommand(WithTestLogger(testCtx, logger), t, outFile, "../"+binary, args...)
		if status != wantStatus {
			t.Fatalf("%s %q: status %d, want %d (%v)", binary, args, status, wantStatus, err)
		}
		return readTestFile(t, outFile)
	}
	// 45000 seconds after midnight it is 12:30. The line of second 45000 has
	// 12:29:58 and the one of second 45060 has 12:30:58.
	checkMinute := func(t *testing.T, out string) {
		t.Helper()
		lines := strings.Split(strings.TrimSpace(out), "\n")
		if len(lines) != 60 || !strings.Contains(lines[0], firstLine) || !strings.Contains(lines[59], "|second=45060|") {
			t.Errorf("got %d lines from %q to %q", len(lines), lines[0], lines[len(lines)-1])
		}
	}

	for _, file := range []string{files.dtail, files.dtailGzip} {
		t.Run("dgrep "+filepath.Base(file), func(t *testing.T) {
			checkMinute(t, run(t, 0, "dgrep", "--plain", "--regex", "STATS", "--time", halfPast, "--files", file))
		})
	}
	t.Run("dcat", func(t *testing.T) {
		checkMinute(t, run(t, 0, "dcat", "--plain", "--time", halfPast, "--files", files.dtail))
	})
	t.Run("dgrep regex and glob", func(t *testing.T) {
		// The file of the day before matches the glob, but not the time.
		out := run(t, 0, "dgrep", "--plain", "--regex", "second=[0-9]*5[|]", "--time", halfPast, "--files", files.dtail+"*")
		if got := strings.Count(out, "\n"); got != 12 {
			t.Errorf("got %d lines, want 6 of each of the two files of the day:\n%s", got, out)
		}
	})
	t.Run("dgrep line numbers", func(t *testing.T) {
		out := run(t, 0, "dgrep", "--regex", "second=45001[|]", "--time", halfPast, "--files", files.dtail)
		if !strings.Contains(out, "|1|day.log|INFO") {
			t.Errorf("the first line of the range is not number 1: %s", out)
		}
	})
	t.Run("dgrep nothing in range", func(t *testing.T) {
		if out := run(t, 0, "dgrep", "--plain", "--time", "2026-12-25", "--files", files.dtail); out != "" {
			t.Errorf("unexpected output: %s", out)
		}
	})
	t.Run("dgrep open range", func(t *testing.T) {
		out := run(t, 0, "dgrep", "--plain", "--time", "2026-12-23 23:59..", "--files", files.dtail)
		if got := strings.Count(out, "\n"); got != 59 {
			t.Errorf("got %d lines, want 59", got)
		}
	})
	t.Run("no timestamps", func(t *testing.T) {
		run(t, 2, "dgrep", "--plain", "--time", halfPast, "--files", files.untimed)
	})
	t.Run("invalid range", func(t *testing.T) {
		run(t, 2, "dgrep", "--time", "13:00..12:00", "--files", files.dtail)
	})

	// 12:30:00 to 13:00:59 is 31 minutes.
	const halfHourLines = 31 * 60
	for _, tc := range []struct{ name, file, query string }{
		{"dmap", files.dtail, "from STATS select count($line),min(second),max(second) group by $hostname"},
		{"dmap gzip", files.dtailGzip, "from STATS select count($line),min(second),max(second) group by $hostname"},
		{"dmap csv", files.csv, "select count($line),min(second),max(second) group by $hostname logformat csv"},
	} {
		for _, extra := range [][]string{nil, {"--timeout", "20"}} {
			t.Run(strings.TrimSpace(tc.name+" "+strings.Join(extra, " ")), func(t *testing.T) {
				csvFile := filepath.Join(t.TempDir(), "result.csv")
				run(t, 0, "dmap", append(extra, "--time", halfHour, "--files", tc.file,
					"--query", tc.query+" outfile "+strconv.Quote(csvFile))...)
				want := fmt.Sprintf("%d,45001.000000,46860.000000", halfHourLines)
				if got := readTestFile(t, csvFile); !strings.Contains(got, want) {
					t.Errorf("result %q does not contain %q", got, want)
				}
			})
		}
	}
}

// TestTimeRangeCSVLeadingBlankLines checks that a time range of all rows gives
// the result of the unfiltered csv file when blank lines precede its header,
// for a file that is read whole and one that is searched.
func TestTimeRangeCSVLeadingBlankLines(t *testing.T) {
	skipIfNotIntegrationTest(t)
	cleanupTmpFiles(t)
	testLogger := NewTestLogger("TestTimeRangeCSVLeadingBlankLines")
	defer writeLogFileIgnoringError(testLogger)

	start := time.Date(2026, 2, 1, 10, 0, 0, 0, time.UTC)
	for name, rows := range map[string]int{"small": 2, "large": 10000} {
		for ending, newline := range map[string]string{"lf": "\n", "crlf": "\r\n"} {
			t.Run(name+" "+ending, func(t *testing.T) {
				var text strings.Builder
				text.WriteString(newline + newline + "time,name" + newline)
				for row := range rows {
					at := start.Add(time.Duration(row) * time.Second).Format(time.DateTime)
					text.WriteString(at + "," + []string{"bob", "alice"}[row%2] + newline)
				}
				file := filepath.Join(t.TempDir(), "input.csv")
				if err := os.WriteFile(file, []byte(text.String()), 0o600); err != nil {
					t.Fatal(err)
				}
				run := func(extra ...string) string {
					testCtx, cancel := createTestContextWithTimeout(t)
					defer cancel()
					csvFile := filepath.Join(t.TempDir(), "result.csv")
					args := append([]string{"--cfg", "none", "--plain", "--files", file, "--query",
						"select name,count(*) order by name logformat csv outfile " + strconv.Quote(csvFile)}, extra...)
					status, err := runCommand(WithTestLogger(testCtx, testLogger), t,
						filepath.Join(t.TempDir(), "stdout"), "../dmap", args...)
					if status != 0 {
						t.Fatalf("dmap %q: status %d (%v)", args, status, err)
					}
					return readTestFile(t, csvFile)
				}
				unfiltered, filtered := run(), run("--time", "2026-02-01")
				for _, name := range []string{"alice", "bob"} {
					if want := fmt.Sprintf("%s,%d\n", name, rows/2); !strings.Contains(unfiltered, want) {
						t.Errorf("unfiltered result %q does not contain %q", unfiltered, want)
					}
				}
				if filtered != unfiltered {
					t.Errorf("result with --time %q, without %q", filtered, unfiltered)
				}
			})
		}
	}
}
