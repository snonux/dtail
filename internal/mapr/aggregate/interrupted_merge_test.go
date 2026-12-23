package aggregate

import (
	"context"
	"testing"
	"time"
)

// A periodic serialization that is interrupted while it sends must keep the
// permit until its unsent groups are back in the live sets. The final
// serialization, which waits for the permit, used to run before that: the
// groups were lost and the result was reported as complete.
func TestInterruptedSerializationKeepsPermitUntilMerged(t *testing.T) {
	const groups = 10
	s := newFinalTestAggregate(t, groups).serializer
	s.prepareOutput(make(chan string)) // Nobody reads it.

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	periodic := make(chan bool, 1)
	go func() { periodic <- s.serialize(ctx) }()
	for deadline := time.Now().Add(10 * time.Second); s.countGroups() != 0; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the periodic serialization did not start")
		}
	}

	// The periodic pass has its snapshot. Hold up its re-merge.
	s.groupMu.Lock()
	cancel()
	waitCtx, stopWaiting := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer stopWaiting()
	if s.acquire(waitCtx) {
		s.release()
		s.groupMu.Unlock()
		t.Fatal("the permit was free before the unsent groups were merged")
	}

	messages := make(chan string, groups)
	s.prepareOutput(messages)
	s.groupMu.Unlock()
	if unsent, ok := s.serializeFinal(context.Background()); !ok || unsent != 0 {
		t.Fatalf("final serialization: unsent=%d ok=%v", unsent, ok)
	}
	if <-periodic {
		t.Error("the interrupted serialization reported success")
	}
	if len(messages) != groups {
		t.Errorf("got %d groups, want %d", len(messages), groups)
	}
}
