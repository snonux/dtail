package integrationtests

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestDMapDelimiterNames selects csv columns named with the delimiters of the
// aggregate wire format, next to columns named like the parts of such a name,
// serverless and through a dserver: every column must show its own values.
func TestDMapDelimiterNames(t *testing.T) {
	skipIfNotIntegrationTest(t)
	logger := NewTestLogger("TestDMapDelimiterNames")
	defer writeLogFileIgnoringError(logger)

	for _, mode := range []string{"serverless", "server"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			input := filepath.Join(dir, "sample.csv")
			if err := os.WriteFile(input, []byte("val,a≔b,a∥b,a,b\n1,10,world,x,y\n1,20,world,x,y\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			outfile := filepath.Join(dir, "out.csv")
			query := "select val,a≔b,a∥b,a,b,avg(a≔b),count(a∥b) group by val logformat csv outfile " + outfile
			args := []string{"--query", query, "--cfg", "none", input}
			parent := context.Background()
			if mode == "server" {
				server := NewTestServer(t)
				if err := server.Start("error"); err != nil {
					t.Fatal(err)
				}
				parent = server.ctx
				commandArgs := NewCommandArgs()
				commandArgs.Servers = []string{server.Address()}
				commandArgs.TrustAllHosts = true
				commandArgs.NoColor = true
				commandArgs.Files = []string{input}
				commandArgs.ExtraArgs = []string{"--query", query}
				args = commandArgs.ToSlice()
			}
			ctx, cancel := context.WithTimeout(parent, 5*time.Minute)
			defer cancel()
			ctx = WithTestLogger(ctx, logger)
			if _, err := runCommand(ctx, t, filepath.Join(dir, "stdout"), "../dmap", args...); err != nil {
				t.Fatal(err)
			}
			want := "val,a≔b,a∥b,a,b,avg(a≔b),count(a∥b)\n1,20,world,x,y,15.000000,2\n"
			if got := readTestFile(t, outfile); got != want {
				t.Errorf("outfile =\n%s\nwant\n%s", got, want)
			}
		})
	}
}
