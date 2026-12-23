package logformat

import (
	"errors"
	"testing"
)

// csvRows parses lines as the lines of one CSV source and returns the values
// of column of the lines taken as data rows.
func csvRows(t *testing.T, column string, lines ...string) []string {
	t.Helper()
	p, err := newCSVParser("host", "UTC", 0)
	if err != nil {
		t.Fatal(err)
	}
	var values []string
	for _, line := range lines {
		fields, err := p.MakeFields(line, "source")
		if errors.Is(err, ErrIgnoreFields) {
			continue
		}
		if err != nil {
			t.Fatalf("%q: %v", line, err)
		}
		values = append(values, fields[column])
	}
	return values
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestCSVSkipsBlankLines(t *testing.T) {
	tests := map[string][]string{
		"first":  {"", "id,v", "a,1", "b,2"},
		"middle": {"id,v", "a,1", "", "b,2"},
		"last":   {"id,v", "a,1", "b,2", ""},
	}
	for name, lines := range tests {
		if got := csvRows(t, "id", lines...); !equalStrings(got, []string{"a", "b"}) {
			t.Errorf("blank %s line: got the rows %q, want a and b", name, got)
		}
	}
}

// The outfile writer writes a record of one empty value as "", which must
// stay a row.
func TestCSVKeepsQuotedEmptyRecord(t *testing.T) {
	if got := csvRows(t, "id", "id", `""`, "a"); !equalStrings(got, []string{"", "a"}) {
		t.Errorf("got the rows %q, want an empty one and a", got)
	}
}

func TestCSVProbeSkipsBlankLines(t *testing.T) {
	p, err := newCSVParser("host", "UTC", 0)
	if err != nil {
		t.Fatal(err)
	}
	var sample ProbeSample
	for _, line := range []string{"", "id,v", "", "a,1", ""} {
		sample.Lines = append(sample.Lines, ProbeLine{Line: line, SourceID: "source"})
	}
	sample.Lines = append(sample.Lines, ProbeLine{SourceID: "blank lines only"})
	result, err := p.Probe(sample)
	if err != nil {
		t.Fatal(err)
	}
	fields := result.Tables[ProbeAnyTable]
	for _, column := range []string{"id", "v"} {
		if _, ok := fields[column]; !ok {
			t.Errorf("column %s not found in %v", column, fields)
		}
	}
}
