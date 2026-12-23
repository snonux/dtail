package integrationtests

import (
	"bytes"
	"os/exec"
	"strings"
	"testing"

	"github.com/mimecast/dtail/internal/config"
)

// TestStartUpErrorIsPrintedOnce: a client that can not start says why on
// stderr, and does not repeat it on stdout, where the data goes.
func TestStartUpErrorIsPrintedOnce(t *testing.T) {
	if !config.Env("DTAIL_INTEGRATION_TEST_RUN_MODE") {
		t.Log("Skipping")
		return
	}
	var stdout, stderr bytes.Buffer
	cmd := exec.Command("../dgrep", "--plain", "--cfg", "none", "--grep", "(", "dcat1a.txt")
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err == nil {
		t.Fatal("dgrep with an invalid regex exited with status 0")
	}
	if strings.Count(stderr.String(), "unable to create dgrep client") != 1 {
		t.Fatalf("stderr = %q, want the error once", stderr.String())
	}
	if stdout.Len() != 0 {
		t.Fatalf("stdout = %q, want nothing", stdout.String())
	}
}
