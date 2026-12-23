package jobs

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mimecast/dtail/internal/clients"
	"github.com/mimecast/dtail/internal/config"
)

type fileWritingClient struct{ path string }

func (w fileWritingClient) Start(context.Context, <-chan string) int {
	if err := os.WriteFile(w.path, []byte("x"), 0o600); err != nil {
		panic(err)
	}
	return 0
}

func TestJobWithQueryStyleOutfileRunsOnce(t *testing.T) {
	for _, format := range []string{"PATH", "append PATH", `"PATH"`} {
		t.Run(format, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "result.csv")
			s := newScheduler(config.RuntimeConfig{Server: &config.ServerConfig{SSHBindAddress: "127.0.0.1"}}, jobTestLoggers)
			calls := 0
			s.newMaprClient = func(config.Args, clients.MaprClientMode) (backgroundClient, error) {
				calls++
				return fileWritingClient{path}, nil
			}
			job := config.Scheduled{}
			job.Name = "job"
			job.Query = "from STATS select count(*)"
			job.Outfile = strings.Replace(format, "PATH", path, 1)
			for range 3 {
				runSingleJob(s, &job)
			}
			if calls != 1 {
				t.Fatalf("ran %d times although its outfile exists", calls)
			}
		})
	}
}

func TestOutfilePath(t *testing.T) {
	for outfile, want := range map[string]string{
		"out/x.csv":        "out/x.csv",
		`"out/x.csv"`:      "out/x.csv",
		"append out/x.csv": "out/x.csv",
		"out/a b,c.csv":    "out/a b,c.csv",
		"":                 "",
	} {
		if got := outfilePath(outfile); got != want {
			t.Errorf("outfilePath(%q) = %q, want %q", outfile, got, want)
		}
	}
}

func TestQueryStyleOutfilesConflict(t *testing.T) {
	plain, quoted := config.Scheduled{}, config.Scheduled{}
	plain.Files, quoted.Files = "/a.log", "/b.log"
	plain.Outfile, quoted.Outfile = "/tmp/x.csv", `append "/tmp/x.csv"`
	now := time.Now()
	if !footprintAt(&plain, now).conflicts(footprintAt(&quoted, now)) {
		t.Error("two jobs writing one file are not recognised as conflicting")
	}
}
