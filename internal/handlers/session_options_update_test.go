package handlers

import (
	"context"
	"testing"

	"github.com/mimecast/dtail/internal/lcontext"
	"github.com/mimecast/dtail/internal/omode"
	"github.com/mimecast/dtail/internal/session"
)

// TestSessionUpdateReplacesTheOutputModes: the quiet and plain modes are
// those of the current workload. Once on, no SESSION UPDATE switched them off
// again, although dtail answered ":reload --plain=false --quiet=false" with
// "reload applied successfully".
func TestSessionUpdateReplacesTheOutputModes(t *testing.T) {
	handler, recorder := newSessionDispatchTestHandler("session-update-options-user")
	readServerMessage(t, handler.serverMessages)
	t.Cleanup(func() {
		if handler.sessionState.cancel != nil {
			handler.sessionState.cancel()
		}
		recorder.wg.Wait()
	})
	send := func(verb, options string) {
		t.Helper()
		payload := mustSessionPayload(t, session.Spec{Mode: omode.TailClient,
			Files: []string{"/var/log/app.log"}, Regex: "ERROR", Options: options})
		handler.handleSessionCommand(context.Background(), lcontext.LContext{}, 3,
			[]string{"SESSION", verb, payload}, func() {})
		readSessionAck(t, handler)
		recorder.waitForStart(t)
	}

	send("START", "")
	for _, tt := range []struct {
		options      string
		quiet, plain bool
	}{
		{options: "quiet=true:plain=true", quiet: true, plain: true},
		{options: "quiet=true", quiet: true},
		{options: ""},
		{options: "plain=true", plain: true},
	} {
		send("UPDATE", tt.options)
		if quiet, plain := handler.quiet.Load(), handler.plain.Load(); quiet != tt.quiet || plain != tt.plain {
			t.Fatalf("after the update with options %q: quiet %t, plain %t", tt.options, quiet, plain)
		}
		// The options of the workload's own commands change nothing more.
		handler.handleOptions(map[string]string{"quiet": "true", "plain": "true"})
		if quiet, plain := handler.quiet.Load(), handler.plain.Load(); quiet != tt.quiet || plain != tt.plain {
			t.Fatalf("a later command changed the modes of %q: quiet %t, plain %t", tt.options, quiet, plain)
		}
	}
}
