package handlers

import (
	"context"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/mimecast/dtail/internal/config"
	"github.com/mimecast/dtail/internal/io/fs"
	"github.com/mimecast/dtail/internal/logtime"
	"github.com/mimecast/dtail/internal/protocol"
)

func TestCapabilitiesListTimeRange(t *testing.T) {
	t.Parallel()
	if capabilities := DetectCapabilities(); !slices.Contains(capabilities, protocol.CapabilityTimeRangeV1) {
		t.Errorf("%v lacks %s", capabilities, protocol.CapabilityTimeRangeV1)
	}
}

func TestContextWithTimeRange(t *testing.T) {
	t.Parallel()
	ctx, err := contextWithTimeRange(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := timeWindowFrom(ctx); ok {
		t.Error("no option gives a window")
	}
	if ctx, err = contextWithTimeRange(ctx, "2026-12-23 12:30"); err != nil {
		t.Fatal(err)
	}
	if window, ok := timeWindowFrom(ctx); !ok || window.From.String() != "2026-12-23 12:30:00" {
		t.Errorf("window %+v, %v", window, ok)
	}
	if _, err := contextWithTimeRange(ctx, "noon"); err == nil {
		t.Error("an invalid range was accepted")
	}
}

func TestJournalTimeArgs(t *testing.T) {
	t.Parallel()
	for text, want := range map[string][]string{
		"2026-12-23 12:30..13:00": {"--since", "2026-12-23 12:30:00", "--until", "2026-12-23 13:00:59.999999"},
		"2026-12-23 12:30..":      {"--since", "2026-12-23 12:30:00"},
		"..2026-12-23":            {"--until", "2026-12-23 23:59:59.999999"},
	} {
		timeRange, err := logtime.ParseRange(text)
		if err != nil {
			t.Fatal(err)
		}
		if got := journalTimeArgs(&fs.TimeSelection{Window: timeRange.Resolve(time.Now())}); !reflect.DeepEqual(got, want) {
			t.Errorf("%q: %q, want %q", text, got, want)
		}
	}
	if got := journalTimeArgs(nil); len(got) != 0 {
		t.Errorf("no selection: %q", got)
	}
}

func TestValidateTimestampFormats(t *testing.T) {
	t.Parallel()
	if err := ValidateTimestampFormats(&config.ServerConfig{TimestampFormats: []string{"02.01.2006 15:04:05"}}); err != nil {
		t.Error(err)
	}
	if err := ValidateTimestampFormats(&config.ServerConfig{TimestampFormats: []string{"%H:%M"}}); err == nil {
		t.Error("an invalid format was accepted")
	}
}
