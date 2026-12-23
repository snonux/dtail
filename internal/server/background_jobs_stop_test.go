package server

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/mimecast/dtail/internal/config"
)

// jobsFunc is a BackgroundJobs calling itself.
type jobsFunc func(context.Context)

func (f jobsFunc) Start(ctx context.Context) { f(ctx) }

// TestStartWaitsForBackgroundJobs checks that a server shutting down lets the
// background jobs end: the process exits after Start, which used to cut off
// what a canceled job still logs and writes.
func TestStartWaitsForBackgroundJobs(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ended := false
	server := &Server{
		cfg: config.RuntimeConfig{
			Server: &config.ServerConfig{SSHBindAddress: "127.0.0.1"},
			Common: &config.CommonConfig{SSHPort: 0},
		},
		logger: serverTestLoggers.Diagnostics,
		stats:  newStats(2, nil),
	}
	server.backgroundJobs = jobsFunc(func(ctx context.Context) {
		cancel()
		<-ctx.Done()
		time.Sleep(100 * time.Millisecond)
		ended = true
	})
	if status, err := server.Start(ctx); status != 0 || err != nil {
		t.Fatalf("Start = %d, %v", status, err)
	}
	if !ended {
		t.Error("Start returned before the background jobs ended")
	}
}

// TestWaitForBackgroundJobsIsBounded checks that a job that does not end can
// not hold up the shutdown for ever.
func TestWaitForBackgroundJobsIsBounded(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		started := time.Now()
		(&Server{}).waitForBackgroundJobs(make(chan struct{}))
		if waited := time.Since(started); waited != backgroundJobsStopWait {
			t.Errorf("waited %v, want %v", waited, backgroundJobsStopWait)
		}
	})
}
