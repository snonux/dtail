package clients

import (
	"strings"
	"testing"
	"time"

	"github.com/mimecast/dtail/internal/config"
	"github.com/mimecast/dtail/internal/omode"
	"github.com/mimecast/dtail/internal/protocol"
)

func TestLiveLine(t *testing.T) {
	var terminal strings.Builder
	line := &liveLine{tty: &terminal, output: &terminal, width: func() int { return 12 }}
	line.draw("10%")
	printTo(line, "one\n")
	printTo(line, "two")
	line.draw("20%") // not in the middle of a row
	printTo(line, "\n")
	line.draw("a text longer than the row")
	line.clear(true)
	line.draw("30%")
	printTo(line, "end\n")
	want := eraseRow + "10%" + eraseRow + "one\ntwo\n" + eraseRow + "a text lon…" + eraseRow + "end\n"
	if got := terminal.String(); got != want {
		t.Errorf("terminal got %q, want %q", got, want)
	}
}

func TestLiveText(t *testing.T) {
	report := progressReport{progressTotals: progressTotals{
		Progress: protocol.Progress{Bytes: 512, Total: 2048}, Reporting: 2, Servers: 6}}
	if got, want := report.liveText(), "[#####---------------]  25%  512B of 2.00KiB  2 of 6 servers"; got != want {
		t.Errorf("liveText() = %q, want %q", got, want)
	}
	report.Rate, report.RateKnown, report.Servers = 512, true, 1
	if got, want := report.liveText(), "[#####---------------]  25%  512B of 2.00KiB  512B/s  3s left"; got != want {
		t.Errorf("liveText() = %q, want %q", got, want)
	}
}

// TestLiveProgressStaysOff: only a person's one-shot read shows the line,
// and tests, scripts and jobs have no terminal on stderr.
func TestLiveProgressStaysOff(t *testing.T) {
	t.Setenv("TERM", "dumb")
	client := &baseClient{Args: config.Args{Mode: omode.CatClient}, profile: clientProfile{liveProgress: true},
		runtime: &clientRuntimeBoundary{clientCfg: &config.ClientConfig{}}}
	if client.wantsLiveProgress() {
		t.Error("a terminal without escape sequences got the line")
	}
	end := client.startLiveProgress()
	end()
}

func TestStatsDrawLiveProgressEveryTick(t *testing.T) {
	s := newTailStats(1, nil, time.Millisecond, nil)
	s.setProgress(func() progressTotals {
		return progressTotals{Progress: protocol.Progress{Bytes: 1, Total: 2}, Reporting: 1, Servers: 1}
	}, nil)
	drawn := 0
	s.live = func(progressReport) { drawn++ }
	s.tickProgress()
	s.tickProgress() // unchanged, but output may have taken the line off
	if drawn != 2 {
		t.Errorf("drawn %d times, want 2", drawn)
	}
}

func TestEmptyResultText(t *testing.T) {
	for _, tt := range []struct {
		table    string
		filtered bool
		want     string
	}{
		{"NOPE", false, "belongs to table NOPE.\n"},
		{"NOPE", true, "belongs to table NOPE, or none passed the where clause.\n"},
		{"", false, "has fields to count.\n"},
	} {
		if got := emptyResultText(tt.table, tt.filtered); !strings.Contains(got, tt.want) || !strings.Contains(got, ":fields") {
			t.Errorf("emptyResultText(%q, %v) = %q", tt.table, tt.filtered, got)
		}
	}
}
