package jobs

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/mimecast/dtail/internal/clients"
	"github.com/mimecast/dtail/internal/clients/clientlog"
	"github.com/mimecast/dtail/internal/config"
	"github.com/mimecast/dtail/internal/logging"
)

type messageLogger struct {
	logging.NopLogger
	messages []string
}

func (l *messageLogger) add(args []any) string {
	message := fmt.Sprint(args...)
	l.messages = append(l.messages, message)
	return message
}

func (l *messageLogger) Warn(args ...any) string { return l.add(args) }
func (l *messageLogger) Info(args ...any) string { return l.add(args) }

type exitingClient int

func (c exitingClient) Start(context.Context, <-chan string) int { return int(c) }

// Several continuous jobs log to one file, so the exit must name its job.
func TestContinuousExitMessageNamesTheJob(t *testing.T) {
	for _, status := range []int{0, 2} {
		logger := &messageLogger{}
		c := newContinuous(config.RuntimeConfig{Server: &config.ServerConfig{SSHBindAddress: "127.0.0.1"}},
			clients.NewLoggerDependencies(clientlog.NopLogger{}, logger, logger))
		c.logger = logger
		c.newMaprClient = func(config.Args, clients.MaprClientMode) (backgroundClient, error) {
			return exitingClient(status), nil
		}
		job := config.Continuous{}
		job.Name = "errors-per-host"
		job.Query = "select count($line)"
		c.runJob(context.Background(), &job)

		want := fmt.Sprintf("Job errors-per-host exited with status %d", status)
		if all := strings.Join(logger.messages, "\n"); !strings.Contains(all, want) {
			t.Errorf("got the messages %q, want one with %q", all, want)
		}
	}
}
