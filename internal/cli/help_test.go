package cli

import (
	"bytes"
	"flag"
	"io"
	"strings"
	"testing"

	"github.com/mimecast/dtail/internal/config"
)

// helpRun parses argv as the client name would and returns the exit status
// and what it wrote.
func helpRun(t *testing.T, name string, argv ...string) (status int, stdout, stderr string) {
	t.Helper()
	var out, errOut bytes.Buffer
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(&errOut)
	var args config.Args
	runner := BindCommonClientFlags(fs, &args)
	deps := clientDependenciesForTest(&errOut)
	deps.argv, deps.stdout = argv, &out
	_, status, ok := runner.prepareClient(name, deps)
	if ok {
		t.Fatalf("%s %q went on", name, argv)
	}
	return status, out.String(), errOut.String()
}

// TestHelpPages checks -h of every client: its page on stdout, status 0,
// with the common flags and where to find the others.
func TestHelpPages(t *testing.T) {
	for name := range helpPages {
		for _, flagName := range []string{"-h", "--help"} {
			status, stdout, stderr := helpRun(t, name, "--plain", flagName)
			if status != 0 || stderr != "" {
				t.Fatalf("%s %s: status %d stderr %q", name, flagName, status, stderr)
			}
			for _, want := range []string{name + ": ", "\nUsage\n  " + name + " ", "\nExamples\n", "\n  --servers LIST ",
				"\n  --plain ", "Every flag: " + name + " --help-all\n"} {
				if !strings.Contains(stdout, want) {
					t.Errorf("%s %s lacks %q:\n%s", name, flagName, want, stdout)
				}
			}
			// Flags this flag set lacks are left out.
			if strings.Contains(stdout, "\n  --grep ") {
				t.Errorf("%s lists a flag it does not have", name)
			}
		}
	}
}

// TestHelpAllAndErrors checks --help-all (every flag, stdout, status 0) and
// that a wrong flag is answered with the error and where the help is.
func TestHelpAllAndErrors(t *testing.T) {
	status, stdout, stderr := helpRun(t, "dgrep", "--help-all")
	if status != 0 || stderr != "" || !strings.Contains(stdout, "-hostname-override") {
		t.Fatalf("status %d stdout %q stderr %q", status, stdout, stderr)
	}
	status, stdout, stderr = helpRun(t, "dgrep", "--gerp", "x")
	if status != 2 || stdout != "" ||
		stderr != "flag provided but not defined: -gerp\nType dgrep -h for help, dgrep --help-all for every flag.\n" {
		t.Fatalf("status %d stdout %q stderr %q", status, stdout, stderr)
	}
}

// TestHelpOfOtherFlagSets checks that a command without a page keeps the
// usage of the flag package.
func TestHelpOfOtherFlagSets(t *testing.T) {
	fs := flag.NewFlagSet("other", flag.ContinueOnError)
	var usage bytes.Buffer
	fs.SetOutput(&usage)
	if bindHelp(fs, "other", nil, io.Discard)() || fs.Lookup(helpAllFlag) != nil {
		t.Fatal("a command without a help page got one")
	}
	if fs.Usage(); usage.String() != "Usage of other:\n" {
		t.Fatalf("usage %q", usage.String())
	}
}
