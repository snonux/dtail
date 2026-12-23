package integrationtests

import (
	"os/exec"
	"regexp"
	"strings"
	"testing"
)

// TestHelpNamesOnlyExistingFlags runs -h and --help-all of every client:
// both succeed on stdout, and each flag of the help page and of its
// examples is one of the client.
func TestHelpNamesOnlyExistingFlags(t *testing.T) {
	skipIfNotIntegrationTest(t)
	flagName := regexp.MustCompile(`(?:^|[\s\[])--([a-zA-Z-]+)`)
	for client, own := range map[string]string{
		"dtail": "grep query no-interactive", "dgrep": "grep invert max", "dcat": "progress", "dmap": "query timeout",
	} {
		page, err := exec.Command("../"+client, "-h").Output()
		if err != nil {
			t.Fatalf("%s -h: %v", client, err)
		}
		all, err := exec.Command("../"+client, "--help-all").Output()
		if err != nil {
			t.Fatalf("%s --help-all: %v", client, err)
		}
		for _, match := range flagName.FindAllStringSubmatch(string(page), -1) {
			if !regexp.MustCompile(`(?m)^  -` + match[1] + `\b`).Match(all) {
				t.Errorf("%s -h names --%s, which %s --help-all lacks", client, match[1], client)
			}
		}
		for _, name := range strings.Fields(own) {
			if !strings.Contains(string(page), "\n  --"+name+" ") {
				t.Errorf("%s -h lacks --%s", client, name)
			}
		}
	}
}
