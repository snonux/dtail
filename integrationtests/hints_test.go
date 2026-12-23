package integrationtests

import (
	"os"
	"strings"
	"testing"
)

// TestMissingArgumentHints: a call that lacks something is answered with
// what to add, on a terminal; elsewhere stderr holds only what failed.
func TestMissingArgumentHints(t *testing.T) {
	skipIfNotIntegrationTest(t)
	const logFile = "hints.log.tmp"
	if err := os.WriteFile(logFile, []byte("one ERROR line\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cleanupFiles(t, logFile)
	for _, tt := range []struct {
		name, want string
		argv       []string
	}{
		{"no files", "dcat: no files given, name them with --files PATH", []string{"../dcat"}},
		{"no pattern", "dgrep: no --grep REGEX given, every line is printed", []string{"../dgrep", "--files", logFile}},
		{"like grep", "write --grep ERROR for the pattern", []string{"../dgrep", "ERROR", logFile}},
		{"unknown table", "dmap: no result: no line of the files belongs to table NOPE.",
			[]string{"../dmap", "--files", logFile, "--query", "from NOPE select count($line)"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			testLogger := NewTestLogger("TestMissingArgumentHints")
			defer writeLogFileIgnoringError(testLogger)
			ctx, cancel := createTestContextWithTimeout(t)
			ctx = WithTestLogger(ctx, testLogger)
			defer cancel()
			argv := append([]string{"/bin/sh", "-c", `TERM=xterm exec "$@"`, "sh", tt.argv[0], "--cfg", "none", "--noColor"},
				tt.argv[1:]...)
			// The exit status, which the hints do not change, is not 0 for
			// the failed reads.
			output, _ := runInteractivePTYCommand(ctx, argv, nil)
			if !strings.Contains(output, tt.want) {
				t.Errorf("output lacks %q:\n%s", tt.want, output)
			}
		})
	}
	if _, stderr := runSplitOutput(t, "../dgrep", "--cfg", "none", "--files", logFile); stderr != "" {
		t.Errorf("stderr of a script = %q, want none", stderr)
	}
}

// TestDTailQueryHasNoEmptyResultHint: the hint on an empty result is for
// dmap; the last interval of a dtail --query may well be empty.
func TestDTailQueryHasNoEmptyResultHint(t *testing.T) {
	skipIfNotIntegrationTest(t)
	const logFile = "hints_dtail.log.tmp"
	if err := os.WriteFile(logFile, []byte("one ERROR line\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cleanupFiles(t, logFile)
	testLogger := NewTestLogger("TestDTailQueryHasNoEmptyResultHint")
	defer writeLogFileIgnoringError(testLogger)
	ctx, cancel := createTestContextWithTimeout(t)
	ctx = WithTestLogger(ctx, testLogger)
	defer cancel()
	output, _ := runInteractivePTYCommand(ctx, []string{"/bin/sh", "-c", `TERM=xterm exec "$@"`, "sh",
		"../dtail", "--cfg", "none", "--no-color", "--no-interactive", "--shutdown-after", "2",
		"--files", logFile, "--query", "from STATS select count($line)"}, nil)
	if strings.Contains(output, "no result") {
		t.Errorf("dtail printed the hint of dmap:\n%s", output)
	}
}
