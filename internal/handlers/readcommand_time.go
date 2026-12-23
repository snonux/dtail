package handlers

import (
	"context"
	"fmt"
	"time"

	"github.com/mimecast/dtail/internal/config"
	"github.com/mimecast/dtail/internal/io/fs"
	"github.com/mimecast/dtail/internal/logtime"
)

type timeWindowKeyType struct{}

var timeWindowKey timeWindowKeyType

// ValidateTimestampFormats checks Server.TimestampFormats.
func ValidateTimestampFormats(serverCfg *config.ServerConfig) error {
	if _, err := logtime.ParseLayouts(serverCfg.TimestampFormats); err != nil {
		return fmt.Errorf("Server.TimestampFormats: %w", err)
	}
	return nil
}

// contextWithTimeRange keeps the value of a command's config.TimeRangeOption
// for the read it starts. Times without a date are on the server's current
// day.
func contextWithTimeRange(ctx context.Context, value string) (context.Context, error) {
	if value == "" {
		return ctx, nil
	}
	timeRange, err := logtime.ParseRange(value)
	if err != nil {
		return ctx, err
	}
	return context.WithValue(ctx, timeWindowKey, timeRange.Resolve(time.Now())), nil
}

// timeWindowFrom returns the time window the command's read is limited to.
func timeWindowFrom(ctx context.Context) (logtime.Window, bool) {
	window, ok := ctx.Value(timeWindowKey).(logtime.Window)
	return window, ok
}

// timeSelection returns the time selection of the command's read, nil for none.
func (r *readCommand) timeSelection(ctx context.Context) *fs.TimeSelection {
	window, ok := timeWindowFrom(ctx)
	if !ok {
		return nil
	}
	return &fs.TimeSelection{Window: window, Layouts: r.timings.timestampLayouts}
}
