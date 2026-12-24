package mapr

import (
	"slices"
	"testing"

	"github.com/mimecast/dtail/internal/logging"
)

// quotedByQueries maps queries around the optional by of group, order and
// rorder to whether they are valid and to the field the clause names.
var quotedByQueries = []struct {
	query string
	valid bool
	field string
}{
	// A quoted by is a field name, with or without the optional by.
	{`select "by" group "by"`, true, "by"},
	{`select "by" group by "by"`, true, "by"},
	{`select "by" order "by"`, true, "by"},
	{`select "by" order by "by"`, true, "by"},
	{`select "by" order "by" desc`, true, "by"},
	{`select "by" rorder "by"`, true, "by"},
	{`select "by" rorder BY "by" asc`, true, "by"},
	{`select "By" group "By"`, true, "By"},
	{`select "BY" order "BY"`, true, "BY"},
	{`select "bY" rorder "bY"`, true, "bY"},
	{"select `by` group `by`", true, "by"},
	{"select `by` order `by`", true, "by"},
	{"select \"by\" group \"`by`\"", true, "by"},
	// A bare by is the optional word, in any case, and no field.
	{`select x group By x`, true, "x"},
	{`select x order BY x`, true, "x"},
	{`select x rorder bY x`, true, "x"},
	{`select "by" group by`, false, ""},
	{`select "by" order by`, false, ""},
	{`select "by" rorder BY`, false, ""},
	{`select "by" group by by`, false, ""},
	{`select "by" group "by" by`, false, ""},
	{`select "by",x order "by" x`, false, ""},
}

// TestQuotedByIsAField checks that only a bare by is the optional word of
// group, order and rorder: a quoted one used to be dropped as that word, so
// group "by" failed with an unexpected end of query.
func TestQuotedByIsAField(t *testing.T) {
	for _, tt := range quotedByQueries {
		q, err := NewQuery(tt.query, logging.NopLogger{})
		if (err == nil) != tt.valid {
			t.Errorf("NewQuery(%q) error = %v, want valid %v", tt.query, err, tt.valid)
		}
		if err != nil {
			continue
		}
		got := q.OrderBy
		if got == "" {
			got = q.GroupKey
		}
		if got != tt.field {
			t.Errorf("NewQuery(%q): group %q order %q, want the field %q", tt.query, q.GroupKey, q.OrderBy, tt.field)
		}
	}
	q, err := NewQuery(`select "by",x group "by" x`, logging.NopLogger{})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"by", "x"}; !slices.Equal(q.GroupBy, want) {
		t.Errorf("group by %q, want %q", q.GroupBy, want)
	}
}

// TestQuotedByPartialAnalysis checks that AnalyzePartial reads by as the
// parser does: a quoted one is the field, after which no by and, in order
// and rorder, only the next clause can follow.
func TestQuotedByPartialAnalysis(t *testing.T) {
	for _, tt := range quotedByQueries {
		if !tt.valid {
			continue
		}
		for _, tok := range AnalyzePartial(tt.query + " ").Tokens {
			if tok.Kind == TokenUnknown || tok.Kind == TokenKeyword && tok.Text[0] == '"' {
				t.Errorf("AnalyzePartial(%q): token %q is %v", tt.query, tok.Text, tok.Kind)
			}
		}
	}
	for query, want := range map[string]Expect{
		`select "by" group "by" `:     ExpectField | ExpectClauseKeyword,
		`select "by" group "By" `:     ExpectField | ExpectClauseKeyword,
		`select "by" order "by" `:     ExpectClauseKeyword,
		`select "by" rorder "BY" `:    ExpectClauseKeyword,
		`select "by" group by `:       ExpectField,
		`select "by" order BY `:       ExpectSelectItem,
		"select `by` rorder `by` ":    ExpectClauseKeyword,
		`select "by" order by "by" `:  ExpectClauseKeyword,
		`select "by" rorder By "by" `: ExpectClauseKeyword,
	} {
		if got := AnalyzePartial(query).Expect; got != want {
			t.Errorf("AnalyzePartial(%q) expects %v, want %v", query, got, want)
		}
	}
}
