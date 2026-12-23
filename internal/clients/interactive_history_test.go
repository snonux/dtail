package clients

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mimecast/dtail/internal/config"
	"github.com/mimecast/dtail/internal/omode"
)

// TestHistoryFile: what was entered in one client is recalled in the next
// one, as that client takes it and without what it does not understand.
func TestHistoryFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state", "dtail", "history")
	h := &controlHistory{onAdd: func(line string) { saveHistory(path, line) }}
	for _, line := range []string{"/ERROR", "from STATS select count($line)", ":relaod", "/ERROR",
		":query from STATS select max($cpu)", ":fields STATS", "", ":fields STATS", "a\x1bb"} {
		h.Add(line)
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("history file: %v, %v", info, err)
	}
	for _, tt := range []struct {
		name string
		args config.Args
		want []string
	}{
		{"dtail", config.Args{Mode: omode.TailClient}, []string{":fields STATS",
			":query from STATS select max($cpu)", "/ERROR", ":query from STATS select count($line)"}},
		{"dgrep", config.Args{Mode: omode.GrepClient}, []string{":fields STATS", "/ERROR"}},
		{"builder", config.Args{Mode: omode.MapClient, QueryBuilder: true}, []string{":fields STATS",
			"from STATS select max($cpu)", "from STATS select count($line)"}},
	} {
		tt.args.HistoryFile, tt.args.What = path, "app.log"
		if got := loadHistory(tt.args); strings.Join(got, "|") != strings.Join(tt.want, "|") {
			t.Errorf("%s recalls\n%q, want\n%q", tt.name, got, tt.want)
		}
	}
	if got := loadHistory(config.Args{Mode: omode.TailClient}); got != nil {
		t.Errorf("history without a file: %q", got)
	}
}

// TestHistoryFileIsCut: the file stays small and keeps the latest lines.
func TestHistoryFileIsCut(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history")
	if err := os.WriteFile(path, []byte(strings.Repeat("/old "+strings.Repeat("x", 100)+"\n", 3000)), 0o600); err != nil {
		t.Fatal(err)
	}
	saveHistory(path, "/new")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if lines := strings.Count(string(data), "\n"); lines != historyFileKeep || !strings.HasSuffix(string(data), "\n/new\n") {
		t.Errorf("%d lines left, ending in %q", lines, data[len(data)-20:])
	}
	if files, _ := os.ReadDir(filepath.Dir(path)); len(files) != 1 {
		t.Errorf("files left: %v", files)
	}
}
