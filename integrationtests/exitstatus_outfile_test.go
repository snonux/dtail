package integrationtests

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestDMapExitStatusOfOutfile checks that dmap exits with status 2 when it
// could not write its final result to the outfile (a missing directory, a
// value csv lines cannot hold), as it does for a failed stdout, and that a
// rejected result leaves no empty outfile behind.
func TestDMapExitStatusOfOutfile(t *testing.T) {
	skipIfNotIntegrationTest(t)
	dir := t.TempDir()
	good, bad := filepath.Join(dir, "good.log"), filepath.Join(dir, "bad.log")
	for file, content := range map[string]string{good: "one\n", bad: "one\rtwo\n"} {
		if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var cases []exitStatusCase
	outfiles := make(map[string]string)
	for _, clause := range []string{"outfile ", "outfile append "} {
		for name, test := range map[string]struct {
			file, outfile string
			want          int
		}{
			"written":           {good, filepath.Join(dir, "result.csv"), 0},
			"missing directory": {good, filepath.Join(dir, "missing", "result.csv"), 2},
			"newline in value":  {bad, filepath.Join(dir, strings.TrimSpace(clause)+"-rejected.csv"), 2},
		} {
			c := exitStatusCase{name: clause + name, cmd: "../dmap", want: test.want,
				args: []string{"--files", test.file, "--query", "select $line " + clause + "\"" + test.outfile + "\""}}
			if test.want != 0 {
				c.wantOutput = "Unable to write final mapreduce result"
				outfiles[c.name] = test.outfile
			}
			cases = append(cases, c)
		}
	}
	// dtail with a query writes its final result when it ends.
	cases = append(cases, exitStatusCase{name: "dtail query", cmd: "../dtail", want: 2,
		wantOutput: "Unable to write final mapreduce result", args: []string{"--shutdownAfter", "2", "--files", good,
			"--query", "select $line outfile \"" + filepath.Join(dir, "missing", "result.csv") + "\""}})
	logger := NewTestLogger("TestDMapExitStatusOfOutfile")
	defer writeLogFileIgnoringError(logger)
	t.Run("Serverless", func(t *testing.T) { runExitStatusCases(t, logger, cases, nil) })
	t.Run("ServerMode", func(t *testing.T) {
		server := NewTestServer(t)
		if err := server.Start("error"); err != nil {
			t.Fatalf("start dserver: %v", err)
		}
		runExitStatusCases(t, logger, cases, []string{"--servers", server.Address(), "--trustAllHosts"})
	})
	for name, outfile := range outfiles {
		if _, err := os.Stat(outfile); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s: the failed export left %s behind: %v", name, outfile, err)
		}
	}
}
