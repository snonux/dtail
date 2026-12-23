package profiling

import (
	"path/filepath"
	"runtime"
	"testing"
)

func TestProfilesOfOneSecondAreKept(t *testing.T) {
	dir := t.TempDir()
	const runs = 3
	for range runs {
		NewProfiler(Config{CPUProfile: true, MemProfile: true, ProfileDir: dir, CommandName: "run"}).Stop()
	}
	for _, kind := range []string{"cpu", "mem", "alloc"} {
		profiles, err := filepath.Glob(filepath.Join(dir, "run_"+kind+"_*.prof"))
		if err != nil {
			t.Fatal(err)
		}
		if len(profiles) != runs {
			t.Errorf("got %d %s profiles of %d runs", len(profiles), kind, runs)
		}
	}
}

// runtime/pprof scales the samples of a profile by the current rate, so
// changing it before writing makes the numbers of the profile wrong.
func TestStopKeepsMemProfileRate(t *testing.T) {
	rate := runtime.MemProfileRate
	NewProfiler(Config{MemProfile: true, ProfileDir: t.TempDir(), CommandName: "rate"}).Stop()
	if runtime.MemProfileRate != rate {
		t.Errorf("MemProfileRate is %d after Stop, want %d", runtime.MemProfileRate, rate)
	}
}
