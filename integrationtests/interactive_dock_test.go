package integrationtests

import (
	"os"
	"regexp"
	"strings"
	"testing"
	"time"
)

// scrollRegion sets the region in which the output scrolls above the dock.
var scrollRegion = regexp.MustCompile("\x1b\\[1;[0-9]+r")

// TestInteractiveDock runs every interactive client and the query builder
// of dmap on a terminal that reports its size, serverless: each shows the
// status bar and the input row, answers in the panel above them, clears a
// typed line with Ctrl-C and gives the whole terminal back at its end.
func TestInteractiveDock(t *testing.T) {
	skipIfNotIntegrationTest(t)
	const query = "from STATS select count($line)"
	for _, tt := range []struct {
		name, client string
		flags        []string
		state        string
	}{
		{name: "dtail", client: "dtail", state: "[LIVE]"},
		{name: "dgrep", client: "dgrep", flags: []string{"--regex", "ERROR"}, state: "[READY]"},
		{name: "dcat", client: "dcat", state: "[READY]"},
		{name: "dmap", client: "dmap", flags: []string{"--query", query}, state: "[READY]"},
		{name: "builder", client: "dmap", state: "[NEW QUERY]"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			const logFile = "interactive_dock.log.tmp"
			output := runDockSession(t, tt.client, "", tt.flags, logFile, []interactiveStep{
				{WaitFor: tt.state, Input: ":feilds"},
				{WaitFor: "did you mean :fields?", Input: ":show"},
				{WaitFor: "| files", Input: "?"},
				{WaitFor: "clears the line", Input: "some text", Raw: true},
				{WaitFor: "> some text", Input: "\x03", Raw: true, Delay: 200 * time.Millisecond},
				// Were the text still there, this would not quit.
				{Delay: 200 * time.Millisecond, Input: "q"},
			})
			if strings.Contains(output, "Interactive query control enabled") {
				t.Errorf("the banner is shown with the dock:\n%q", output)
			}
			regions := scrollRegion.FindAllStringIndex(output, -1)
			if end := strings.LastIndex(output, "\x1b[r"); len(regions) == 0 || end < regions[len(regions)-1][0] {
				t.Errorf("the scroll region was not ended:\n%q", output)
			}
		})
	}
}

// TestInteractiveDockFilter: a filter is announced in the output, and
// Enter pauses it and lets it go on.
func TestInteractiveDockFilter(t *testing.T) {
	skipIfNotIntegrationTest(t)
	const logFile = "interactive_dock_filter.log.tmp"
	output := runDockSession(t, "dgrep", "", []string{"--regex", "ERROR"}, logFile, []interactiveStep{
		{WaitFor: "one ERROR line", Input: "/WARN"},
		{WaitFor: "one WARN line", Input: ""},
		{WaitFor: "[PAUSED]", Input: ""},
		{WaitFor: "/WARN/", Delay: 500 * time.Millisecond, Input: ":q"},
	})
	rule := strings.Index(output, logFile+": /WARN/ ─")
	if line := strings.Index(output, "one WARN line"); rule < 0 || line < rule {
		t.Errorf("the line that announces the filter is at %d, the first match at %d:\n%q", rule, line, output)
	}
	if paused := strings.LastIndex(output, "[PAUSED]"); strings.LastIndex(output, "[READY]") < paused {
		t.Errorf("the session is still paused:\n%q", output)
	}
}

// TestInteractiveWithoutDock: --plain, a terminal without escape sequences
// and Client.StatusBarDisable keep the display without a dock.
func TestInteractiveWithoutDock(t *testing.T) {
	skipIfNotIntegrationTest(t)
	const configFile = "interactive_nodock.json.tmp"
	if err := os.WriteFile(configFile, []byte(`{"Client": {"StatusBarDisable": true}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	cleanupFiles(t, configFile)
	for _, tt := range []struct {
		name, env string
		flags     []string
	}{
		{name: "plain", flags: []string{"--plain"}},
		{name: "dumb terminal", env: "TERM=dumb"},
		{name: "status bar disabled", flags: []string{"--cfg", configFile}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			output := runDockSession(t, "dtail", tt.env, tt.flags, "interactive_nodock.log.tmp",
				[]interactiveStep{{WaitFor: ":quit to end", Input: ":quit"}})
			if scrollRegion.MatchString(output) {
				t.Errorf("a dock was drawn:\n%q", output)
			}
		})
	}
}

// runDockSession runs client interactively on logFile, on a terminal of 100
// columns and 30 rows, with env ("NAME=value") set.
func runDockSession(t *testing.T, client, env string, flags []string, logFile string,
	steps []interactiveStep) string {

	t.Helper()
	testLogger := NewTestLogger("TestInteractiveDock")
	defer writeLogFileIgnoringError(testLogger)
	ctx, cancel := createTestContextWithTimeout(t)
	ctx = WithTestLogger(ctx, testLogger)
	defer cancel()
	if err := os.WriteFile(logFile, []byte("one ERROR line\none WARN line\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cleanupFiles(t, logFile)

	argv := append([]string{"/bin/sh", "-c", `stty cols 100 rows 30; export TERM=xterm ` + env + `; exec "$@"`, "sh",
		"../" + client, "--cfg", "none", "--logger", "stdout", "--logLevel", "error",
		"--noColor", "--files", logFile, "--interactive-query"}, flags...)
	output, err := runInteractivePTYCommand(ctx, argv, steps)
	if err != nil {
		t.Fatalf("%s: %v\noutput:\n%q", client, err, output)
	}
	return output
}
