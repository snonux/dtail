package mapr

import (
	"slices"
	"strings"
	"testing"

	"github.com/mimecast/dtail/internal/logging"
)

// TestParseQueryRejectsDuplicateSelect checks that a query selecting one
// storage key twice fails to parse with an error naming it. Such a query used
// to aggregate every line into the shared key once per select field, e.g.
// count(x),count(x) counted each line twice.
func TestParseQueryRejectsDuplicateSelect(t *testing.T) {
	tests := []struct {
		name, query, want string
	}{
		{"count twice", "select count(x),count(x) from STATS",
			"'select' clause has 'count(x)' more than once"},
		{"sum twice with space", "select sum($x), sum($x) from STATS group by $h",
			"'select' clause has 'sum($x)' more than once"},
		{"avg twice", "select avg(x),avg(x) from STATS",
			"'select' clause has 'avg(x)' more than once"},
		{"not adjacent", "select count(x),sum(x),min(x),count(x) from STATS",
			"'select' clause has 'count(x)' more than once"},
		{"percentile twice", "select percentile(x),percentile(x) from STATS",
			"'select' clause has 'percentile(x)' more than once"},
		{"plain field twice", "select x,x from STATS",
			"'select' clause has 'x' more than once"},
		{"plain and quoted field", "select x,`x` from STATS",
			"'select' clause has 'x' more than once"},
		{"quoted field named like aggregation first", "select `count(x)`,count(x) from STATS",
			"'select' clause has both the field `count(x)` and the aggregation count(x)"},
		{"aggregation first", "select count(x),`count(x)` from STATS",
			"'select' clause has both the field `count(x)` and the aggregation count(x)"},
		{"quoted field named like last", "select last(x),`last(x)` from STATS",
			"'select' clause has both the field `last(x)` and the aggregation last(x)"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			q, err := NewQuery(tt.query, logging.NopLogger{})
			if err == nil {
				t.Fatalf("NewQuery(%q) = %v, want an error", tt.query, q)
			}
			if !strings.Contains(err.Error(), invalidQuery+tt.want) {
				t.Fatalf("NewQuery(%q) error = %q, want it to contain %q",
					tt.query, err, invalidQuery+tt.want)
			}
		})
	}
}

// TestParseQueryAcceptsDistinctSelect checks that select fields with distinct
// storage keys still parse, also when they aggregate the same field in
// different ways or name different fields that look alike.
func TestParseQueryAcceptsDistinctSelect(t *testing.T) {
	queries := []string{
		"select count(x),sum(x),avg(x),min(x),max(x),last(x),len(x),percentage(x)," +
			"percentile(x),x from STATS",
		"select count($x),count(x),count(`x`) from STATS",
		"select `count(x)`,count($x),`sum(x)` from STATS",
		"select count(x) from STATS group by x order by count(x)",
		// The group by field selected next to an aggregation of it.
		"select x,count(x) from STATS group by x",
		"select $hostname,count($hostname),sum(lat) from STATS group by $hostname",
		// A field used in the where clause and in the select clause.
		"select lat,count(lat) from STATS where lat > 10 group by lat",
		"select status,count(lat) from STATS where status eq ok group by status",
	}
	for _, query := range queries {
		q, err := NewQuery(query, logging.NopLogger{})
		if err != nil {
			t.Errorf("NewQuery(%q) error = %v", query, err)
			continue
		}
		seen := make(map[string]bool, len(q.Select))
		for _, sc := range q.Select {
			if seen[sc.FieldStorage] {
				t.Errorf("NewQuery(%q) has storage key %q twice", query, sc.FieldStorage)
			}
			seen[sc.FieldStorage] = true
		}
	}
}

// TestParseQueryRejectsAggregationWithoutField checks that every aggregation
// needs a field, also in quotes. The empty field name used to be accepted: no
// line has such a field, so count() reported 0 and sum() no row at all.
// AnalyzePartial must mark the aggregation as rejected, too.
func TestParseQueryRejectsAggregationWithoutField(t *testing.T) {
	items := []string{`"count()"`}
	for _, name := range AggregationNames() {
		items = append(items, name+"()")
	}
	for _, item := range items {
		query := "select " + item + ",count(*) from STATS group by *"
		q, err := NewQuery(query, logging.NopLogger{})
		want := invalidQuery + "missing field name in 'select' aggregation: " + strings.Trim(item, `"`)
		if err == nil {
			t.Errorf("NewQuery(%q) = %v, want an error", query, q)
		} else if !strings.Contains(err.Error(), want) {
			t.Errorf("NewQuery(%q) error = %q, want it to contain %q", query, err, want)
		}
		if tok := AnalyzePartial(query).Tokens[1]; tok.Kind != TokenUnknown || tok.Text != item {
			t.Errorf("AnalyzePartial(%q): token %v, want %q to be unknown", query, tok, item)
		}
	}
	if _, err := NewQuery("select median() from STATS", logging.NopLogger{}); err == nil ||
		!strings.Contains(err.Error(), "Unknown aggregation in 'select' clause: median") {
		t.Errorf("select median(): error = %v, want the unknown aggregation", err)
	}
}

// TestParseQueryAcceptsStarAndEscapedAggregationNames checks that count(*) and
// a field whose escaped name looks like an aggregation without a field stay
// valid.
func TestParseQueryAcceptsStarAndEscapedAggregationNames(t *testing.T) {
	q, err := NewQuery("select count(*),`count()` from STATS group by * order by `count()`", logging.NopLogger{})
	if err != nil {
		t.Fatal(err)
	}
	want := []selectCondition{
		{Field: "*", FieldStorage: "count(*)", Operation: Count},
		{Field: "count()", FieldStorage: "count()", Operation: Last},
	}
	if !slices.Equal(q.Select, want) {
		t.Errorf("select fields = %v, want %v", q.Select, want)
	}
}
