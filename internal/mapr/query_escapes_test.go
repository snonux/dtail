package mapr

import "testing"

// A quoted or backticked "and" is an operand, not the word joining two
// conditions; it used to be dropped, which broke the condition it started.
func TestWhereEscapedAndIsAnOperand(t *testing.T) {
	for _, query := range []string{
		"select count($line) from STATS where a eq 1 `and` eq 2",
		"select count($line) from STATS where a eq 1, `and` eq 2",
		"select count($line) from STATS where a eq 1 and `and` eq 2",
		"select count($line) from STATS where a eq 1 AND 2 eq `and`",
	} {
		q, err := NewQuery(query, nil)
		if err != nil {
			t.Errorf("%s: %v", query, err)
			continue
		}
		if !q.WhereClause(map[string]string{"a": "1", "and": "2"}) {
			t.Errorf("%s: expected a=1,and=2 to match", query)
		}
		if q.WhereClause(map[string]string{"a": "1", "and": "3"}) {
			t.Errorf("%s: expected and=3 not to match", query)
		}
	}

	q, err := NewQuery(`select count($line) from STATS where a eq 1 "and" eq a`, nil)
	if err != nil {
		t.Fatal(err)
	}
	if q.WhereClause(map[string]string{"a": "1"}) {
		t.Error(`expected the string "and" not to equal a=1`)
	}
}

// A number on the right side of set is that number, also when the line has a
// field of that name (such as a CSV column titled 404). In backticks it is the
// field, and so are the words ParseFloat reads as numbers.
func TestSetNumberIsALiteral(t *testing.T) {
	q, err := NewQuery("select $a from STATS set $a = 404, $b = `404`, $c = inf, $d = 1.50 group by $a", nil)
	if err != nil {
		t.Fatal(err)
	}
	fields := map[string]string{"404": "x", "inf": "y"}
	if err := q.SetClause(fields); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"$a": "404", "$b": "x", "$c": "y", "$d": "1.50"} {
		if got := fields[name]; got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
}
