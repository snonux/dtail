package mapr

import "testing"

// TestNumericWhereRejectsNonFiniteValues checks that a field holding a word
// strconv.ParseFloat reads as NaN or an infinity is no number to any numeric
// operator, on either side of it. NaN != 3 and +Inf > 3 are true for floats.
func TestNumericWhereRejectsNonFiniteValues(t *testing.T) {
	values := []string{"NaN", "nan", "Inf", "+Inf", "-Inf", "infinity", "-infinity", "1e999", "abc", ""}
	for _, op := range WhereOperators() {
		if op.Kind != NumericOperator {
			continue
		}
		for _, condition := range []string{
			"n " + op.Name + " 3", "3 " + op.Name + " n",
			"n " + op.Name + " m", "m " + op.Name + " n", "n " + op.Name + " n",
		} {
			query, err := NewQuery("select n where "+condition, nil)
			if err != nil {
				t.Fatalf("%q: %v", condition, err)
			}
			for _, value := range values {
				if query.WhereClause(map[string]string{"n": value, "m": "3"}) {
					t.Errorf("n=%q matches %q", value, condition)
				}
			}
		}
	}
}

// TestNumericWhereKeepsFiniteValues checks that finite numbers in any
// notation still compare, and that string operators still see a NaN value.
func TestNumericWhereKeepsFiniteValues(t *testing.T) {
	for _, tc := range []struct {
		condition, value string
		want             bool
	}{
		{"n != 3", "4", true},
		{"n != 3", "3", false},
		{"3 != n", "4", true},
		{"n == 3", "3.0", true},
		{"n < 3", "-1e3", true},
		{"n > 3", "1e308", true},
		{"n == 16", "0x10p0", true},
		{`n eq "NaN"`, "NaN", true},
		{`n ne "3"`, "NaN", true},
	} {
		query, err := NewQuery("select n where "+tc.condition, nil)
		if err != nil {
			t.Fatalf("%q: %v", tc.condition, err)
		}
		if got := query.WhereClause(map[string]string{"n": tc.value}); got != tc.want {
			t.Errorf("n=%q with %q: got %v, want %v", tc.value, tc.condition, got, tc.want)
		}
	}
}
