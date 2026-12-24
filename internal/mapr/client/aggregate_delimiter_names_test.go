package client

import (
	"context"
	"strings"
	"testing"

	"github.com/mimecast/dtail/internal/logging"
	"github.com/mimecast/dtail/internal/mapr"
)

// roundTripLine aggregates one line (field name to value) with query as a
// dserver does, sends the set over the wire format and returns the row the
// client renders for it.
func roundTripLine(t *testing.T, queryStr string, line map[string]string) string {
	t.Helper()
	query := mustSessionStateQuery(t, queryStr)
	set := mapr.NewAggregateSet()
	for _, sc := range query.Select {
		if value, ok := line[sc.Field]; ok {
			if err := set.Aggregate(sc.FieldStorage, sc.Operation, value, false); err != nil {
				t.Fatalf("Aggregate(%s): %v", sc.FieldStorage, err)
			}
		}
	}
	set.Samples = 1
	ch := make(chan string, 1)
	if !set.Serialize(context.Background(), "host1", ch, logging.NopLogger{}) {
		t.Fatal("Serialize() did not send the set")
	}
	state := aggregateServerMessages(t, queryStr, []serverMessages{{"srv1", []string{<-ch}}})
	snapshot := state.Snapshot()
	result, _, err := snapshot.GlobalGroup.Result(snapshot.Query, 10, nil)
	if err != nil {
		t.Fatalf("Result() error = %v", err)
	}
	rows := strings.Split(strings.TrimRight(result, "\n"), "\n")
	return strings.Join(strings.Fields(strings.ReplaceAll(rows[len(rows)-1], "|", " ")), " ")
}

// TestAggregateDelimiterNamesRoundTrip verifies that a field whose name holds
// a delimiter of the wire format keeps its value on the way from the server's
// set to the client's result, with every aggregation, and never writes to
// another selected field.
func TestAggregateDelimiterNamesRoundTrip(t *testing.T) {
	names := map[string]string{
		"key value delimiter": "a≔b",
		"part delimiter":      "a∥b",
		"both":                "≔a∥≔b∥",
		"delimiter only":      "∥",
		"no delimiter":        "a||b",
		"other runes of the delimiters' first byte": "a∦≕b",
	}
	aggregations := []struct{ name, value, want string }{
		{"last", "hello", "hello"},
		{"count", "hello", "1"},
		{"len", "hello", "5.000000"},
		{"sum", "7", "7.000000"},
		{"min", "7", "7.000000"},
		{"max", "7", "7.000000"},
		{"avg", "7", "7.000000"},
		{"percentage", "7", "100.000000"},
		{"percentile", "7", "100.000000"},
	}
	for testName, name := range names {
		t.Run(testName, func(t *testing.T) {
			if got := roundTripLine(t, "select "+name+" group by host logformat csv",
				map[string]string{name: "hello"}); got != "hello" {
				t.Errorf("plain field %s = %q, want %q", name, got, "hello")
			}
			for _, agg := range aggregations {
				field := agg.name + "(" + name + ")"
				got := roundTripLine(t, "select "+field+" group by host logformat csv",
					map[string]string{name: agg.value})
				if got != agg.want {
					t.Errorf("%s = %q, want %q", field, got, agg.want)
				}
			}
		})
	}
}

// TestAggregateDelimiterNamesStayApart selects names which are parts of each
// other once cut at a delimiter: each must get its own value only, also when
// the line lacks some of them.
func TestAggregateDelimiterNamesStayApart(t *testing.T) {
	const query = "select a,b,a≔b,a∥b,a||b group by host logformat csv"
	got := roundTripLine(t, query, map[string]string{
		"a": "1", "b": "2", "a≔b": "3", "a∥b": "4", "a||b": "5"})
	if want := "1 2 3 4 5"; got != want {
		t.Errorf("row = %q, want %q", got, want)
	}
	// Only the names with a delimiter have a value: a and b stay empty.
	got = roundTripLine(t, "select a,b,count(a),a≔b,a∥b group by host logformat csv",
		map[string]string{"a≔b": "3", "a∥b": "4"})
	if want := "0 3 4"; got != want {
		t.Errorf("row = %q, want %q", got, want)
	}
}
