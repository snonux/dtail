package common

import (
	"os/exec"
	"strings"
)

// GetGitCommit returns the current git commit hash (short form)
func GetGitCommit() string {
	cmd := exec.Command("git", "rev-parse", "--short", "HEAD")
	output, err := cmd.Output()
	if err != nil {
		return "unknown"
	}
	return strings.TrimSpace(string(output))
}
