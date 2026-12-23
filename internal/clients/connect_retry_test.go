package clients

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/mimecast/dtail/internal/clients/clientlog"
	"github.com/mimecast/dtail/internal/clients/connectors"
	"github.com/mimecast/dtail/internal/clients/handlers"
	"github.com/mimecast/dtail/internal/config"
	"github.com/mimecast/dtail/internal/ssh/client"

	gossh "golang.org/x/crypto/ssh"
)

// refusedConnector is a connector whose dial is refused.
type refusedConnector struct {
	finalTestConnector
}

func (*refusedConnector) LastDialError() error { return syscall.ECONNREFUSED }

// newRefusedConnector returns a connector to srv1 with a refused dial, whose
// handler never saw a session.
func newRefusedConnector(starts func()) *refusedConnector {
	return &refusedConnector{finalTestConnector{
		retryTestConnector: retryTestConnector{server: "srv1", handler: &statusTestHandler{status: -1}},
		run:                func(context.Context) { starts() },
	}}
}

// problemLogger records the warnings and errors logged.
type problemLogger struct {
	clientlog.NopLogger
	mu    sync.Mutex
	lines []string
}

func (l *problemLogger) record(args []any) string {
	line := strings.TrimSpace(fmt.Sprintln(args...))
	l.mu.Lock()
	defer l.mu.Unlock()
	l.lines = append(l.lines, line)
	return line
}

func (l *problemLogger) Warn(args ...any) string  { return l.record(args) }
func (l *problemLogger) Error(args ...any) string { return l.record(args) }

func (l *problemLogger) text() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return strings.Join(l.lines, "\n")
}

// TestRefusedServerIsReportedBeforeTheRetry: a one-shot client whose server
// refuses the connection says so at once, with the wait until the next
// attempt, and does not call the session that never came up cut short. The
// exit status is the one of the attempt that worked.
func TestRefusedServerIsReportedBeforeTheRetry(t *testing.T) {
	t.Parallel()
	logger := &problemLogger{}
	c := &baseClient{mu: newBaseClientMu(), throttleCh: make(chan struct{}, 1),
		loggers: LoggerDependencies{Client: logger}.normalized()}
	c.stats = newTailStats(1, nil, 0, nil)
	var beforeRetry string
	c.connections = []connectors.Connector{newRefusedConnector(func() {})}
	c.connectionFactory = func(server string, _ []gossh.AuthMethod, _ client.HostKeyCallback,
		_ SessionSpec, _ bool) connectors.Connector {
		return &finalTestConnector{
			retryTestConnector: retryTestConnector{server: server,
				handler: &statusTestHandler{outcome: handlers.SessionOutcome{Completed: true}}},
			run: func(context.Context) { beforeRetry = logger.text() },
		}
	}

	status := c.runConnectionsBacklog(context.Background(), c.connections)
	if status != 0 {
		t.Fatalf("status = %d after a retry that worked, want 0", status)
	}
	for _, want := range []string{"srv1", "trying again in 2s (attempt 1 of 3)", "connection refused"} {
		if !strings.Contains(beforeRetry, want) {
			t.Fatalf("logged before the retry: %q, want it to contain %q", beforeRetry, want)
		}
	}
	if got := logger.text(); strings.Contains(got, "close handshake") {
		t.Fatalf("a session that never came up was reported as cut short: %q", got)
	}
}

// TestHealthClientDialsOnce: dtailhealth reports a refused server at once, as
// a monitoring check has a timeout of its own, while dcat tries it again.
func TestHealthClientDialsOnce(t *testing.T) {
	t.Parallel()
	args := config.Args{ServersStr: "srv1:1", ConnectionsPerCPU: 1}
	args.NoAuthKey = true
	args.TrustAllHosts = true
	args.SSHAuthMethods = []gossh.AuthMethod{gossh.Password("unused")}
	health, err := NewHealthClient(args, clientTestRuntimeConfig(), LoggerDependencies{})
	if err != nil {
		t.Fatalf("NewHealthClient: %v", err)
	}
	starts := 0
	health.connections = []connectors.Connector{newRefusedConnector(func() { starts++ })}
	health.stats = newTailStats(1, nil, 0, nil)

	began := time.Now()
	health.runConnections(context.Background(), make(chan string))
	if took := time.Since(began); starts != 1 || took > initialRetryDelay {
		t.Fatalf("%d dials in %s, want one without a retry", starts, took)
	}
}

// TestInterruptPauseEndsWithTheClient: the pause of the logger after the
// first Ctrl-C ends when the client does (the second Ctrl-C). Handlers with
// output left to log would otherwise keep the client waiting for it.
func TestInterruptPauseEndsWithTheClient(t *testing.T) {
	t.Parallel()
	s := newTailStats(1, nil, time.Minute, nil)
	s.setInterruptOutput(&strings.Builder{})
	ended := make(chan struct{})
	s.ended = ended
	done := make(chan struct{})
	go func() {
		defer close(done)
		s.printStatsDueInterrupt([]string{"Hint: Hit Ctrl+C again to exit"})
	}()
	select {
	case <-done:
		t.Fatal("the pause ended before the client did")
	case <-time.After(20 * time.Millisecond):
	}
	close(ended)
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("the pause outlived the client")
	}
}
