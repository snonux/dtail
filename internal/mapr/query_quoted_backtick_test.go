package mapr

import (
	"testing"

	"github.com/mimecast/dtail/internal/logging"
)

// TestQuotedBackticksAreLiteral checks that the backticks of a double-quoted
// string belong to it, in where on both sides and in set: they used to be
// stripped as if the string was an escaped field name, so
// where $line eq "`alpha`" selected the line alpha.
func TestQuotedBackticksAreLiteral(t *testing.T) {
	fields := func(foo string) map[string]string {
		return map[string]string{"foo": foo, "alpha": "field alpha", "`alpha`": "field with backticks"}
	}
	for _, tt := range []struct {
		where   string
		matches map[string]bool
	}{
		{"foo eq \"`alpha`\"", map[string]bool{"`alpha`": true, "alpha": false}},
		{"\"`alpha`\" eq foo", map[string]bool{"`alpha`": true, "alpha": false}},
		{"foo ne \"`alpha`\"", map[string]bool{"`alpha`": false, "alpha": true}},
		{"foo contains \"`alpha`\"", map[string]bool{"x `alpha` y": true, "alpha": false}},
		{"foo eq \"``\"", map[string]bool{"``": true, "": false}},
		{"foo eq \"``alpha``\"", map[string]bool{"``alpha``": true, "`alpha`": false}},
		{"foo eq \"`a b`\" and foo ne \"a b\"", map[string]bool{"`a b`": true, "a b": false}},
		// A bareword in backticks stays an escaped field name.
		{"foo eq `alpha`", map[string]bool{"field alpha": true, "`alpha`": false, "alpha": false}},
		{"`foo` eq \"alpha\"", map[string]bool{"alpha": true, "`alpha`": false}},
	} {
		q, err := NewQuery("select foo where "+tt.where, logging.NopLogger{})
		if err != nil {
			t.Errorf("where %s: %v", tt.where, err)
			continue
		}
		for foo, want := range tt.matches {
			if got := q.WhereClause(fields(foo)); got != want {
				t.Errorf("where %s: foo=%q matches %v, want %v", tt.where, foo, got, want)
			}
		}
	}
	for value, want := range map[string]string{
		"\"`alpha`\"": "`alpha`",
		"\"``\"":      "``",
		"\"alpha\"":   "alpha",
		"`alpha`":     "field alpha",
	} {
		q, err := NewQuery("select $x set $x = "+value, logging.NopLogger{})
		if err != nil {
			t.Errorf("set $x = %s: %v", value, err)
			continue
		}
		line := fields("")
		if err := q.SetClause(line); err != nil {
			t.Fatal(err)
		}
		if line["$x"] != want {
			t.Errorf("set $x = %s gives %q, want %q", value, line["$x"], want)
		}
	}
}

// TestQuotedBackticksEscapeNames checks that the clauses in which a quoted
// word is a name, not a string, still take backticks inside the quotes as
// an escape: it is how a name with a blank and a parenthesis is written.
func TestQuotedBackticksEscapeNames(t *testing.T) {
	q, err := NewQuery("select \"`f (y)`\" group by \"`f (y)`\" order by \"`f (y)`\" from \"`stats`\"",
		logging.NopLogger{})
	if err != nil {
		t.Fatal(err)
	}
	const name = "f (y)"
	if q.Select[0].Field != name || q.Select[0].Operation != Last || q.GroupBy[0] != name ||
		q.OrderBy != name || q.Table != "STATS" {
		t.Errorf("parsed as %v, want the name %q everywhere", q, name)
	}
}

// TestQuotedBacktickOperatorAgreement checks that the parser and
// AnalyzePartial read a quoted token in the operator position alike: with
// its backticks, which make it no operator.
func TestQuotedBacktickOperatorAgreement(t *testing.T) {
	for query, valid := range map[string]bool{
		"select foo where foo \"eq\" foo":   true,
		"select foo where foo \"`eq`\" foo": false,
		"select foo where foo `eq` foo":     true,
		"select foo set $a \"=\" foo":       true,
		"select foo set $a \"`=`\" foo":     false,
		"select foo set $a `=` foo":         true,
	} {
		_, err := NewQuery(query, logging.NopLogger{})
		if (err == nil) != valid {
			t.Errorf("NewQuery(%q) error = %v, want valid %v", query, err, valid)
		}
		known := true
		for _, tok := range AnalyzePartial(query + " ").Tokens {
			known = known && tok.Kind != TokenUnknown
		}
		if known != valid {
			t.Errorf("AnalyzePartial(%q): every token known %v, want %v", query, known, valid)
		}
	}
}
