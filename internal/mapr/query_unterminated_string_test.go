package mapr

import (
	"strings"
	"testing"

	"github.com/mimecast/dtail/internal/logging"
)

// TestUnterminatedStringIsRejected checks that a query whose last double
// quote is not closed fails to parse, in every clause: it used to run as if
// the quote was closed at the end of the query, with whatever part of the
// filter was typed.
func TestUnterminatedStringIsRejected(t *testing.T) {
	for _, query := range []string{
		`select name where name eq "alpha`,
		`select name where name eq "alpha limit 5`,
		`select name where name eq "`,
		`select name where name eq "alpha" and name ne "`,
		`select name where "alpha`,
		`select $x set $x = "alpha`,
		`select $x set $x = "`,
		`select "name`,
		`select name from "stats`,
		`select name group by "name`,
		`select name order by "name`,
		`select name logformat "csv`,
		`select name limit "5`,
		`select name outfile "out.csv`,
		`select name"`,
		`"`,
	} {
		q, err := NewQuery(query, logging.NopLogger{})
		if err == nil {
			t.Errorf("NewQuery(%q) = %v, want an error", query, q)
			continue
		}
		if !strings.Contains(err.Error(), "invalid query: unterminated string") {
			t.Errorf("NewQuery(%q) error = %v, want an unterminated string", query, err)
		}
	}
	_, err := NewQuery(`select name where a eq "x" and name eq "alpha beta`, logging.NopLogger{})
	if err == nil || !strings.Contains(err.Error(), `"alpha beta`) {
		t.Errorf("error = %v, want the unterminated string named", err)
	}
}

// TestTerminatedStringsStayValid checks that closed strings, empty ones at
// the end of the query included, are no unterminated ones.
func TestTerminatedStringsStayValid(t *testing.T) {
	for query, want := range map[string]map[string]bool{
		`select name where name eq "alpha"`:    {"alpha": true, "beta": false, "": false},
		`select name where name eq ""`:         {"alpha": false, "": true},
		`select name where name ne "" `:        {"alpha": true, "": false},
		`select name where name eq "" limit 5`: {"alpha": false, "": true},
	} {
		q, err := NewQuery(query, logging.NopLogger{})
		if err != nil {
			t.Errorf("NewQuery(%q): %v", query, err)
			continue
		}
		for name, match := range want {
			if got := q.WhereClause(map[string]string{"name": name}); got != match {
				t.Errorf("%q matches name=%q %v, want %v", query, name, got, match)
			}
		}
	}
	q, err := NewQuery(`select $x set $x = ""`, logging.NopLogger{})
	if err != nil {
		t.Fatal(err)
	}
	fields := map[string]string{"$x": "old"}
	if err := q.SetClause(fields); err != nil || fields["$x"] != "" {
		t.Errorf("set to an empty string: %q, %v", fields["$x"], err)
	}
}

// TestUnterminatedStringStaysCompletable checks that AnalyzePartial and
// AnalyzeQuery, which read queries still being typed, take the open string
// NewQuery rejects: as a string with no unknown token, the word under the
// cursor.
func TestUnterminatedStringStaysCompletable(t *testing.T) {
	for _, tt := range []struct {
		query, word string
		expect      Expect
	}{
		{`select name where name eq "alpha be`, "alpha be", ExpectValue},
		{`select name where name eq "`, "", ExpectValue},
		{`select $x set $x = "al`, "al", 0},
	} {
		if _, err := NewQuery(tt.query, logging.NopLogger{}); err == nil {
			t.Errorf("NewQuery(%q) succeeded, want an error", tt.query)
		}
		p := AnalyzePartial(tt.query)
		if !p.InQuote || p.Word != tt.word || p.Expect != tt.expect {
			t.Errorf("AnalyzePartial(%q): in quote %v, word %q, expect %v; want %q, %v",
				tt.query, p.InQuote, p.Word, p.Expect, tt.word, tt.expect)
		}
		for _, tokens := range [][]PartialToken{p.Tokens, AnalyzeQuery(tt.query).Tokens} {
			if last := tokens[len(tokens)-1]; last.Kind != TokenString {
				t.Errorf("%q: last token %q is %v, want a string", tt.query, last.Text, last.Kind)
			}
		}
	}
}
