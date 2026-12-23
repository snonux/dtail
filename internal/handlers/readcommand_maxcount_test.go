package handlers

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mimecast/dtail/internal/io/fs"
	"github.com/mimecast/dtail/internal/lcontext"
	"github.com/mimecast/dtail/internal/omode"
	"github.com/mimecast/dtail/internal/regex"
)

// TestFollowReadStopsAtMaxCount follows a file with old content (dtail --max)
// and checks that the read stops once the limit is reached: it used to start
// over from the beginning of the file, printing the first matches of the old
// content again and again.
func TestFollowReadStopsAtMaxCount(t *testing.T) {
	tests := []struct {
		name string
		ltx  lcontext.LContext
		want int
	}{
		{"max", lcontext.LContext{MaxCount: 2}, 2},
		{"max and after context", lcontext.LContext{MaxCount: 2, AfterContext: 1}, 2},
		{"max and before context", lcontext.LContext{MaxCount: 2, BeforeContext: 1}, 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "app.log")
			if err := os.WriteFile(path, []byte("old 1\nold 2\nold 3\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			handler := newSessionTestHandler("readcommand-maxcount-user")
			handler.readTimings.readRetryInterval = time.Millisecond
			command := newReadCommand(handler, omode.TailClient)
			writer := chanLineWriter(make(chan string, 1024))

			target, err := fs.NewValidatedReadTarget(path)
			if err != nil {
				t.Fatal(err)
			}
			reader, err := makeReader(readerFactoryOptions{target: &target, path: path, globID: "app.log"},
				omode.TailClient, true)
			if err != nil {
				t.Fatal(err)
			}

			ctx, cancel := context.WithCancel(context.Background())
			done := make(chan struct{})
			go func() {
				defer close(done)
				command.executeReadLoop(ctx, tt.ltx, path, "app.log", regex.NewNoop(), reader,
					command.readViaProcessor(path, "app.log", writer))
			}()
			defer func() {
				cancel()
				<-done
			}()

			got := followedLines(t, path, writer, tt.want)
			// The read loop used to read the file again after its 1 ms interval.
			select {
			case line := <-writer:
				t.Fatalf("got line %q after the max count was reached, following %q", line, got)
			case <-done:
				t.Fatal("the read ended, which ends the session: the client reconnects and prints further matches")
			case <-time.After(300 * time.Millisecond):
			}
			for _, line := range got {
				if !strings.HasPrefix(line, "new ") {
					t.Fatalf("got lines %q, want only lines appended after the start", got)
				}
			}
		})
	}
}

// chanLineWriter sends the content of every line it is given.
type chanLineWriter chan string

func (w chanLineWriter) WriteLineData(lineContent []byte, _ uint64, _ string) error {
	w <- strings.TrimSuffix(string(lineContent), "\n")
	return nil
}

func (chanLineWriter) WriteServerMessage(string) error { return nil }

func (chanLineWriter) Flush() error { return nil }

// followedLines appends lines to the file at path until the read following it
// passed count lines on, and returns those. The first lines appended may be
// older than the read, which starts at the end of the file.
func followedLines(t *testing.T, path string, lines <-chan string, count int) []string {
	t.Helper()
	file, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = file.Close() }()

	var got []string
	deadline := time.After(20 * time.Second)
	for number := 1; len(got) < count; number++ {
		if _, err := fmt.Fprintf(file, "new %d\n", number); err != nil {
			t.Fatal(err)
		}
		select {
		case line := <-lines:
			got = append(got, line)
		case <-time.After(20 * time.Millisecond):
		case <-deadline:
			t.Fatalf("got only lines %q", got)
		}
	}
	return got
}
