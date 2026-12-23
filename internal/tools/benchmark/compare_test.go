package benchmark

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	quickResult = "BenchmarkQuick/dcat-8  1  100 ns/op\n"
	otherResult = "BenchmarkDCatSimple/10MB-8  1  200 ns/op\n"
)

func TestIsQuickBaseline(t *testing.T) {
	const head = "Git commit: abc\nTag: BenchmarkQuick\n----\ngoos: linux\n"
	for content, want := range map[string]bool{
		head + quickResult + "PASS\n":               true,
		head + otherResult + quickResult + "PASS\n": false,
		head + quickResult + otherResult + "PASS\n": false,
		head + "PASS\n":                             false,
	} {
		if got := isQuickBaseline(content); got != want {
			t.Errorf("isQuickBaseline = %v, want %v for:\n%s", got, want, content)
		}
	}
}

// TestCompareSavesComparison runs the comparison with a go command that prints
// a fixed result and checks that all benchmarks of a full baseline are run and
// that the saved report holds the comparison, not only its header.
func TestCompareSavesComparison(t *testing.T) {
	dir := t.TempDir()
	argsFile := filepath.Join(dir, "args")
	writeScript(t, filepath.Join(dir, "go"), "echo \"$@\" > '"+argsFile+"'\necho 'BenchmarkQuick/dcat-8  1  150 ns/op'\n")
	writeScript(t, filepath.Join(dir, "benchstat"), "echo 'no such benchmark' && exit 1\n")
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))

	baseline := filepath.Join(dir, "baseline_1.txt")
	if err := os.WriteFile(baseline, []byte(otherResult+quickResult), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := compareWithBaseline(&Config{BaselineDir: dir, BaselinePath: baseline}); err != nil {
		t.Fatal(err)
	}

	args, err := os.ReadFile(argsFile)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(args), "BenchmarkQuick") {
		t.Errorf("a full baseline is compared with quick benchmarks only: go %s", args)
	}
	reports, err := filepath.Glob(filepath.Join(dir, "comparison_*.txt"))
	if err != nil || len(reports) != 1 {
		t.Fatalf("got reports %v, error %v, want one report", reports, err)
	}
	report, err := os.ReadFile(reports[0])
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"-" + quickResult, "+BenchmarkQuick/dcat-8  1  150 ns/op"} {
		if !strings.Contains(string(report), want) {
			t.Errorf("report lacks %q:\n%s", want, report)
		}
	}
	if strings.Contains(string(report), "no such benchmark") {
		t.Errorf("report holds the output of the failed benchstat:\n%s", report)
	}
}

func writeScript(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body), 0o700); err != nil {
		t.Fatal(err)
	}
}
