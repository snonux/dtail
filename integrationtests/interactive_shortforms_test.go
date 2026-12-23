package integrationtests

import (
	"os"
	"strings"
	"testing"
)

// TestInteractiveShortForms runs the same lines in every interactive client
// and in the query builder of dmap, on a PTY, serverless: ? helps, :files
// prints and changes the files, a mistyped command is answered with the one
// meant and q ends the session with exit status 0. In dtail and dgrep
// /WARN shows only the lines matching it.
func TestInteractiveShortForms(t *testing.T) {
	skipIfNotIntegrationTest(t)
	const query = "from STATS select count($line)"
	for _, tt := range []struct {
		name, client string
		flags        []string
		filters      bool
	}{
		{name: "dtail", client: "dtail", filters: true},
		{name: "dgrep", client: "dgrep", flags: []string{"--regex", "ERROR", "--invert"}, filters: true},
		{name: "dcat", client: "dcat"},
		{name: "dmap", client: "dmap", flags: []string{"--query", query}},
		{name: "builder", client: "dmap"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			testInteractiveShortForms(t, tt.client, tt.flags, tt.filters)
		})
	}
}

func testInteractiveShortForms(t *testing.T, client string, flags []string, filters bool) {
	testLogger := NewTestLogger("TestInteractiveShortForms")
	defer writeLogFileIgnoringError(testLogger)
	ctx, cancel := createTestContextWithTimeout(t)
	ctx = WithTestLogger(ctx, testLogger)
	defer cancel()

	const logFile, otherFile = "interactive_short.log.tmp", "interactive_short_other.log.tmp"
	for _, path := range []string{logFile, otherFile} {
		if err := os.WriteFile(path, []byte("one ERROR line\none WARN line\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	cleanupFiles(t, logFile, otherFile)

	steps := []interactiveStep{
		{WaitFor: ":help", Input: ":feilds"},
		{WaitFor: "did you mean :fields?", Input: ":files"},
		{WaitFor: "files=", Input: "?"},
		{WaitFor: "? is :help", Input: ":files " + otherFile},
	}
	last := "reload applied successfully"
	if filters {
		steps = append(steps, interactiveStep{WaitFor: last, Input: "/WARN"}, interactiveStep{WaitFor: "WARN", Input: ":s"})
		last = "invert=false"
	} else if len(flags) == 0 && client == "dmap" {
		last = "files set"
	}
	steps = append(steps, interactiveStep{WaitFor: last, Input: "q"})
	argv := append([]string{"../" + client, "--cfg", "none", "--logger", "stdout", "--logLevel", "error",
		"--noColor", "--files", logFile, "--interactive-query"}, flags...)
	output, err := runInteractivePTYCommand(ctx, argv, steps)
	if err != nil {
		t.Fatalf("%s: %v\noutput:\n%s", client, err, output)
	}
	if !strings.Contains(output, "files="+logFile) || !strings.Contains(output, "quitting interactive session") {
		t.Fatalf("%s output:\n%s", client, output)
	}
	if filters && !strings.Contains(output, `regex="WARN"`) {
		t.Fatalf("%s did not filter for WARN:\n%s", client, output)
	}
}
