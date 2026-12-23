package mapr

import (
	"strings"
	"testing"
)

func TestEmptyClausesAreRejected(t *testing.T) {
	tests := map[string]string{
		"select a group by limit 5":           "'group' clause",
		"select a where limit 5":              "after 'where'",
		"select a set limit 5":                "after 'set'",
		"select a set":                        "after 'set'",
		"select a where b eq c and limit 3":   "after 'and'",
		"select a where b eq c, d eq 1 and":   "after 'and'",
		"select a where b eq c and and d < 1": "invalid query",
	}
	for query, want := range tests {
		_, err := NewQuery(query, nil)
		if err == nil {
			t.Errorf("%q is accepted", query)
		} else if !strings.Contains(err.Error(), want) {
			t.Errorf("%q: got the error %q, want it to contain %q", query, err, want)
		}
	}
}

func TestLastOrderClauseDecidesTheDirection(t *testing.T) {
	tests := map[string]bool{
		"select a,b rorder by a order by b": false,
		"select a,b order by a rorder by b": true,
	}
	for text, reverse := range tests {
		query, err := NewQuery(text, nil)
		if err != nil {
			t.Fatalf("%q: %v", text, err)
		}
		if query.OrderBy != "b" || query.ReverseOrder != reverse {
			t.Errorf("%q: got the order %s reverse=%v, want b reverse=%v",
				text, query.OrderBy, query.ReverseOrder, reverse)
		}
	}
}

func TestNumericOperatorReadsInfAndNanAsFields(t *testing.T) {
	for _, name := range []string{"inf", "nan", "infinity", "Inf"} {
		query, err := NewQuery("select a where "+name+" < 3", nil)
		if err != nil {
			t.Fatal(err)
		}
		if !query.WhereClause(map[string]string{name: "1"}) {
			t.Errorf("the field %s of 1 does not match %s < 3", name, name)
		}
		if query.WhereClause(map[string]string{name: "4"}) {
			t.Errorf("the field %s of 4 matches %s < 3", name, name)
		}
		if got := operandKind(token{str: name, isBareword: true}, true); got == TokenNumber {
			t.Errorf("%s is highlighted as a number", name)
		}
	}
	for _, number := range []string{"3", "-3.5", "+1e3", ".5"} {
		if kind, _ := floatOperand(number); kind != Float {
			t.Errorf("%s is no number", number)
		}
	}
}
