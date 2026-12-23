//go:build linux

package journal

import (
	"context"
	"strings"
	"testing"

	journaltest "github.com/mimecast/dtail/internal/io/journal/testhelper"
	"github.com/mimecast/dtail/internal/lcontext"
	"github.com/mimecast/dtail/internal/regex"
)

func TestReaderDropsJournalctlNotices(t *testing.T) {
	entries := []string{
		"Dec 23 10:00:00 host app[1]: -- Boot failed --",
		"Dec 23 10:00:01 host app[1]: two lines",
		"                             -- Boot --",
		"-- a separator of its own --",
	}
	journaltest.InstallMock(t, journaltest.Scenario{Default: journaltest.Invocation{Lines: append([]string{
		"-- Logs begin at Mon 2026-01-05 10:00:00 UTC, end at Wed 2026-12-23 10:00:00 UTC. --",
		"-- Boot 0123456789abcdef0123456789abcdef --", "-- Reboot --", "-- No entries --"}, entries...)}})
	reader, err := NewReader(ReaderOptions{SourceID: "journal-id"})
	if err != nil {
		t.Fatal(err)
	}
	p := &captureProcessor{}
	if err := reader.Start(context.Background(), lcontext.LContext{}, p, regex.NewNoop()); err != nil {
		t.Fatal(err)
	}
	if got, want := strings.Join(p.lines, ""), strings.Join(entries, "\n")+"\n"; got != want {
		t.Fatalf("lines = %q, want %q", got, want)
	}
}
