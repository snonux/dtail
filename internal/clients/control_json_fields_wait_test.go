package clients

import (
	"context"
	"errors"
	"slices"
	"testing"
	"testing/synctest"
	"time"
)

// TestControlFieldsWaitsForTheFirstSession checks that a fields request that
// arrives before dmap holds its first session, when a probe round has no
// connection to ask and ends at once, waits for that session's answer instead
// of answering that there is none yet. The wait is bounded, and a server that
// was asked and failed ends it.
func TestControlFieldsWaitsForTheFirstSession(t *testing.T) {
	const upAfter = 2 * time.Second
	for name, test := range map[string]struct {
		connects bool
		err      error
		servers  []string
		wait     time.Duration
	}{
		"session comes up": {connects: true, servers: []string{"srv"}, wait: upAfter},
		"server fails":     {connects: true, err: errors.New("boom"), servers: []string{}, wait: upAfter},
		"no session":       {servers: []string{}, wait: probeNowWait},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				conn, handler := probeTestConnection("srv")
				handler.err = test.err
				c, _ := newProbeTestClient([]string{"/a.log"}, conn)
				c.QueryBuilder, c.What = true, "/a.log" // the prober asks held sessions only
				ctx, cancel := context.WithCancel(t.Context())
				defer func() { cancel(); c.prober.wait() }()
				c.prober.start(ctx)
				synctest.Wait() // the first round found no session
				if test.connects {
					time.AfterFunc(upAfter, func() { // as holdSession does
						c.setHeld(conn, true)
						c.prober.request()
					})
				}

				start := time.Now()
				s := &controlSession{client: c, pause: &interactivePause{}}
				answer, err := s.fields(ctx, controlRequest{})
				if err != nil {
					t.Fatal(err)
				}
				if fields := answer.(controlFields); !slices.Equal(fields.Servers, test.servers) {
					t.Errorf("answered after %s by %q (%s), want %q", time.Since(start), fields.Servers, fields.Note, test.servers)
				}
				if waited := time.Since(start); waited != test.wait {
					t.Errorf("waited %s, want %s", waited, test.wait)
				}
			})
		})
	}
}

// TestControlFieldsAnswersAtOnceWithoutAConnection checks that a fields
// request of a session without a query builder (dtail, dmap --query) does not
// wait when no connection is up or connecting: nothing starts a probe round
// when dtail reconnects, so the wait lasted its 5 s for nothing and kept every
// other request, quit included, waiting too.
func TestControlFieldsAnswersAtOnceWithoutAConnection(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		conn, handler := probeTestConnection("srv")
		close(handler.done) // its dial failed, the reconnect is still to come
		c, _ := newProbeTestClient([]string{"/a.log"}, conn)
		ctx, cancel := context.WithCancel(t.Context())
		defer func() { cancel(); c.prober.wait() }()
		c.prober.start(ctx)
		synctest.Wait()

		start := time.Now()
		s := &controlSession{client: c, pause: &interactivePause{}}
		answer, err := s.fields(ctx, controlRequest{})
		if err != nil {
			t.Fatal(err)
		}
		if fields := answer.(controlFields); len(fields.Servers) != 0 || fields.Note == "" {
			t.Errorf("answer %+v, want a note that no server answered", fields)
		}
		if waited := time.Since(start); waited != 0 {
			t.Errorf("waited %s without a connection to ask", waited)
		}
	})
}
