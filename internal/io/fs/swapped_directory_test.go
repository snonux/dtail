package fs

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mimecast/dtail/internal/lcontext"
	"github.com/mimecast/dtail/internal/omode"
	"github.com/mimecast/dtail/internal/regex"
)

func TestFollowCompressedFileTruncatedInPlace(t *testing.T) {
	path := filepath.Join(t.TempDir(), "app.log.gz")
	old := strings.Repeat("some old line which is long 0123456789 abc\nxyz1\nq9\n", 2) + "a longer first content zzyyxxwwvvuu"
	if err := os.WriteFile(path, gzipMember(t, old), 0o600); err != nil {
		t.Fatal(err)
	}
	reader := newFollowReadFile(path, "glob", nil, defaultMaxLineLength, testLogger)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	p := &stoppingProcessor{want: 2, stop: cancel}
	time.AfterFunc(300*time.Millisecond, func() {
		// What "gzip -c new > app.log.gz" does.
		_ = os.WriteFile(path, gzipMember(t, "new 1\nnew 2\n"), 0o600)
	})
	for ctx.Err() == nil {
		_ = reader.Start(ctx, lcontext.LContext{}, p, regex.NewNoop())
	}
	if got := strings.Join(p.lines, "|"); got != "new 1|new 2" {
		t.Fatalf("lines after the truncation = %q", got)
	}
}

// stoppingProcessor calls stop once it got want lines.
type stoppingProcessor struct {
	captureProcessor
	want int
	stop func()
}

func (p *stoppingProcessor) ProcessLine(content *bytes.Buffer, count uint64, sourceID string) error {
	err := p.captureProcessor.ProcessLine(content, count, sourceID)
	if len(p.lines) >= p.want {
		p.stop()
	}
	return err
}

func TestParentSwappedForSymlink(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	allowed, denied := filepath.Join(base, "allowed", "dir"), filepath.Join(base, "denied")
	for d, c := range map[string]string{allowed: "ok\n", denied: "SECRET\n"} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(d, "shadow"), []byte(c), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	target, err := NewValidatedReadTarget(filepath.Join(allowed, "shadow"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(allowed, allowed+"2"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(denied, allowed); err != nil {
		t.Fatal(err)
	}
	fd, err := target.Open()
	if err != nil {
		return
	}
	defer func() { _ = fd.Close() }()
	data, _ := io.ReadAll(fd)
	t.Fatalf("read %q through the swapped directory", data)
}

func TestFollowReadLeavesAllowedTreeAtRotation(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	allowed, denied := filepath.Join(base, "allowed", "dir"), filepath.Join(base, "denied")
	for d, c := range map[string]string{allowed: "ok\n", denied: "SECRET\n"} {
		_ = os.MkdirAll(d, 0o700)
		if err := os.WriteFile(filepath.Join(d, "shadow"), []byte(c), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	target, err := NewValidatedReadTarget(filepath.Join(allowed, "shadow"))
	if err != nil {
		t.Fatal(err)
	}
	reader, err := NewReadFile(ReadOptions{Mode: omode.TailClient, Target: &target, FilePath: target.ResolvedPath(),
		GlobID: "g", SeekEOF: true, MaxLineLength: defaultMaxLineLength, Logger: testLogger})
	if err != nil {
		t.Fatal(err)
	}
	p := &captureProcessor{}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	go func() {
		time.Sleep(300 * time.Millisecond)
		_ = os.Rename(allowed, allowed+"2")
		_ = os.Symlink(denied, allowed)
	}()
	// the loop of readCommand.executeReadLoop
	for ctx.Err() == nil && len(p.lines) == 0 {
		_ = reader.Start(ctx, lcontext.LContext{}, p, regex.NewNoop())
		time.Sleep(100 * time.Millisecond)
		if strings.Contains(strings.Join(p.lines, ""), "SECRET") {
			break
		}
	}
	if len(p.lines) > 0 {
		t.Fatalf("follow read delivered %q", p.lines)
	}
}

// TestOpenAfterDirectoryWasRecreated checks that a rotation that renames the
// whole directory and creates it again does not end a follow read.
func TestOpenAfterDirectoryWasRecreated(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(base, "logs")
	write := func(content string) {
		t.Helper()
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "app.log"), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("old\n")
	target, err := NewValidatedReadTarget(filepath.Join(dir, "app.log"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(dir, dir+".1"); err != nil {
		t.Fatal(err)
	}
	write("new\n")
	fd, err := target.Open()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = fd.Close() }()
	if data, _ := io.ReadAll(fd); string(data) != "new\n" {
		t.Fatalf("read %q", data)
	}
}
