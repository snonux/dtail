package integrationtests

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	gossh "golang.org/x/crypto/ssh"
)

// TestInteractiveHistoryFile: Up recalls what was entered in an earlier
// session, also of another client, unless Client.HistoryDisable is set.
func TestInteractiveHistoryFile(t *testing.T) {
	skipIfNotIntegrationTest(t)
	const logFile = "interactive_history.log.tmp"
	stateDir := t.TempDir()
	env := "XDG_STATE_HOME=" + stateDir
	history := filepath.Join(stateDir, "dtail", "history")

	configFile := filepath.Join(t.TempDir(), "off.json")
	if err := os.WriteFile(configFile, []byte(`{"Client": {"HistoryDisable": true}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	enterFilter := []interactiveStep{
		{WaitFor: "[READY]", Input: "/WARN"},
		{WaitFor: "/WARN/", Input: ":quit", Delay: 200 * time.Millisecond},
	}
	runDockSession(t, "dgrep", env, []string{"--cfg", configFile, "--regex", "ERROR"}, logFile, enterFilter)
	if _, err := os.Stat(history); !os.IsNotExist(err) {
		t.Fatalf("history file with HistoryDisable: %v", err)
	}
	runDockSession(t, "dgrep", env, []string{"--regex", "ERROR"}, logFile, enterFilter)
	runDockSession(t, "dtail", env, nil, logFile, []interactiveStep{
		{WaitFor: "[LIVE]", Input: "\x1b[A\x1b[A", Raw: true, Delay: 200 * time.Millisecond},
		{WaitFor: "> /WARN", Input: "\x03", Raw: true, Delay: 200 * time.Millisecond},
		{Input: "q", Delay: 200 * time.Millisecond},
	})
	if data, err := os.ReadFile(history); err != nil || string(data) != "/WARN\n:quit\nq\n" {
		t.Errorf("history file: %q, %v", data, err)
	}
}

// TestNamesAndFingerprint: the dashed flag names work in the server and
// the clients, dtailhealth takes its server in every way the clients do,
// and the question about an unknown host shows the fingerprint of its key.
func TestNamesAndFingerprint(t *testing.T) {
	skipIfNotIntegrationTest(t)
	testLogger := NewTestLogger("TestNamesAndFingerprint")
	defer writeLogFileIgnoringError(testLogger)
	ctx, cancel := createTestContextWithTimeout(t)
	ctx = WithTestLogger(ctx, testLogger)
	defer cancel()

	const logFile = "names.log.tmp"
	if err := os.WriteFile(logFile, []byte("one line\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cleanupFiles(t, logFile)
	port := getUniquePortNumber()
	hostKey := filepath.Join(t.TempDir(), "host_key")
	if _, _, _, err := startCommand(ctx, t, "", "../dserver", "--cfg", "none", "--logger", "stdout",
		"--log-level", "error", "--bind-address", "localhost", "--host-key-path", hostKey,
		"--port", fmt.Sprint(port)); err != nil {
		t.Fatal(err)
	}
	if err := waitForServerReady(ctx, "localhost", port); err != nil {
		t.Fatal(err)
	}
	server := fmt.Sprintf("localhost:%d", port)

	for _, args := range [][]string{{"--server", server}, {"--servers", server}, {server}} {
		output, err := exec.CommandContext(ctx, "../dtailhealth", args...).CombinedOutput()
		if want := "OK: All fine at " + server; err != nil || !strings.Contains(string(output), want) {
			t.Errorf("dtailhealth %v: %v, %q, want %q", args, err, output, want)
		}
	}

	argv := []string{"../dcat", "--cfg", "none", "--logger", "stdout", "--log-level", "error", "--no-color",
		"--known-hosts-path", filepath.Join(t.TempDir(), "known_hosts"), "--servers", server, "--files", logFile}
	output, err := runInteractivePTYCommand(ctx, argv, []interactiveStep{{WaitFor: "d=details", Input: "y"}})
	if err != nil || !strings.Contains(output, "one line") {
		t.Errorf("dcat: %v\n%q", err, output)
	}
	key, err := os.ReadFile(hostKey)
	if err != nil {
		t.Fatal(err)
	}
	want := regexp.QuoteMeta(server) + " ssh-[a-z0-9]+ " + regexp.QuoteMeta(privateKeyFingerprint(t, key))
	if !regexp.MustCompile(want).MatchString(output) {
		t.Errorf("the question lacks %s:\n%q", want, output)
	}
}

// privateKeyFingerprint returns the SHA256 fingerprint of a host key file.
func privateKeyFingerprint(t *testing.T, pemKey []byte) string {
	t.Helper()
	signer, err := gossh.ParsePrivateKey(pemKey)
	if err != nil {
		t.Fatal(err)
	}
	return gossh.FingerprintSHA256(signer.PublicKey())
}
