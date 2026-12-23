//go:build linux

package journal

import (
	"context"
	"testing"

	journaltest "github.com/mimecast/dtail/internal/io/journal/testhelper"
	"github.com/mimecast/dtail/internal/lcontext"
	"github.com/mimecast/dtail/internal/regex"
)

// TestFollowReportsMaxCountReached checks that a follow read ended by its
// max-count limit is told apart from one to retry.
func TestFollowReportsMaxCountReached(t *testing.T) {
	journaltest.InstallMock(t, journaltest.Scenario{
		Default: journaltest.Invocation{FollowLines: []string{"alpha", "beta", "gamma"}},
	})
	reader, err := NewReader(ReaderOptions{SourceID: "journal-id", Follow: true})
	if err != nil {
		t.Fatalf("new reader: %v", err)
	}

	if reader.MaxCountReached() {
		t.Fatal("max count reached before the read")
	}
	if err := reader.Start(context.Background(), lcontext.LContext{MaxCount: 2},
		&captureProcessor{}, regex.NewNoop()); err != nil {
		t.Fatalf("start reader: %v", err)
	}
	if !reader.MaxCountReached() {
		t.Fatal("max count not reported as reached")
	}
}
