package handlers

import (
	"context"
	"strings"
	"testing"

	"github.com/mimecast/dtail/internal/lcontext"
	"github.com/mimecast/dtail/internal/omode"
	"github.com/mimecast/dtail/internal/session"
)

func TestUpdateWithInvalidTimeKeepsRunningWorkload(t *testing.T) {
	handler, recorder := newSessionDispatchTestHandler("time-user")
	readServerMessage(t, handler.serverMessages)
	send := func(verb, options string) string {
		payload := mustSessionPayload(t, session.Spec{Mode: omode.TailClient,
			Files: []string{"/var/log/app.log"}, Regex: "ERROR", Options: options})
		handler.handleSessionCommand(context.Background(), lcontext.LContext{}, 3,
			[]string{"SESSION", verb, payload}, func() {})
		return readSessionAck(t, handler)
	}
	send("START", "")
	started := recorder.waitForStart(t)
	if ack := send("UPDATE", "time=noon"); !strings.Contains(ack, "session err") {
		t.Errorf("answer = %q, want an error", ack)
	}
	if started.ctx.Err() != nil || !handler.sessionState.activeSession() {
		t.Fatalf("rejected update ended the workload: %v, active %v", started.ctx.Err(), handler.sessionState.activeSession())
	}
}
