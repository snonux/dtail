package integrationtests

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// A client that can not write its output, as to /dev/full, whose writes all
// fail with "no space left on device", must say so and fail. It used to print
// nothing and exit 0.
func TestOutputErrorFailsTheClient(t *testing.T) {
	skipIfNotIntegrationTest(t)
	if _, err := os.Stat("/dev/full"); err != nil {
		t.Skip("needs /dev/full: ", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	port := getUniquePortNumber()
	const bindAddress = "localhost"
	if _, _, _, err := startCommand(ctx, t, "", "../dserver", "--cfg", "none", "--logger", "stdout",
		"--logLevel", "error", "--bindAddress", bindAddress, "--port", fmt.Sprint(port)); err != nil {
		t.Fatal(err)
	}
	if err := waitForServerReady(ctx, bindAddress, port); err != nil {
		t.Fatal(err)
	}

	clients := map[string][]string{
		"dcat":  {"--files", "dcat1a.txt"},
		"dgrep": {"--regex", ".", "--files", "dcat1a.txt"},
		"dmap":  {"--query", "from STATS select count($line) group by $hostname", "--files", "mapr_testdata.log"},
	}
	modes := map[string][]string{
		"Serverless": nil,
		"ServerMode": {"--servers", fmt.Sprintf("%s:%d", bindAddress, port), "--trustAllHosts"},
	}
	for name, args := range clients {
		for mode, modeArgs := range modes {
			t.Run(name+mode, func(t *testing.T) {
				full, err := os.OpenFile("/dev/full", os.O_WRONLY, 0)
				if err != nil {
					t.Fatal(err)
				}
				defer closeIgnoringError(full)
				var stderr bytes.Buffer
				all := append([]string{"--cfg", "none", "--plain", "--noColor"}, append(modeArgs, args...)...)
				cmd := exec.CommandContext(ctx, "../"+name, all...)
				cmd.Stdout, cmd.Stderr = full, &stderr
				err = cmd.Run()
				var exit *exec.ExitError
				if !errors.As(err, &exit) || exit.ExitCode() != 2 {
					t.Errorf("got %v, want exit status 2", err)
				}
				if !strings.Contains(stderr.String(), "no space left on device") {
					t.Errorf("stderr does not name the error: %s", stderr.String())
				}
			})
		}
	}
}
