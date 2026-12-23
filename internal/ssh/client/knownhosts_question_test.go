package client

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestHostKeyQuestionHasOneQuestionMark: the prompt adds the question mark
// behind the question, which ended in "??" with one of its own.
func TestHostKeyQuestionHasOneQuestionMark(t *testing.T) {
	knownHostsPath := filepath.Join(t.TempDir(), "known_hosts")
	if err := os.WriteFile(knownHostsPath, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	callback := newTestKnownHostsCallback(t, knownHostsPath, false, &recordingLogger{})
	read, write, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout := os.Stdout
	os.Stdout = write
	defer func() { os.Stdout = stdout }()
	withPromptInput(t, "no\n", func() {
		callback.promptAddHosts([]unknownHost{testPromptHost()})
	})
	_ = write.Close()
	question, err := io.ReadAll(read)
	if err != nil {
		t.Fatal(err)
	}
	if want := "Do you want to trust these hosts? ("; !strings.Contains(string(question), want) {
		t.Fatalf("question %q, want it to contain %q", question, want)
	}
}
