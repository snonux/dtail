package mapr

import (
	"strings"
	"testing"

	"github.com/mimecast/dtail/internal/logging"
)

// TestRepeatedWhereClausesAllHold checks that the conditions of every where
// clause must hold, as if they were joined with and: a later clause, also an
// empty one at the end of the query, used to replace the earlier conditions,
// so lines they exclude were returned.
func TestRepeatedWhereClausesAllHold(t *testing.T) {
	tests := []struct {
		query      string
		conditions int
		// matches are the values of n, of 1, 2 and 3, that pass.
		matches string
	}{
		{"select n where n == 1 where n == 2", 2, ""},
		{"select n where n == 1 and n == 2", 2, ""},
		{"select n where n >= 2 where n <= 2", 2, "2"},
		{"select n where n >= 2 group by n where n <= 2 limit 5", 2, "2"},
		{"where n > 1 select n WHERE n < 3 where n ne 3", 3, "2"},
		{"select n where n == 1 where", 1, "1"},
		// The documented where without a condition at the end of the query.
		{"select n where", 0, "123"},
	}
	for _, tt := range tests {
		q, err := NewQuery(tt.query, logging.NopLogger{})
		if err != nil {
			t.Errorf("NewQuery(%q): %v", tt.query, err)
			continue
		}
		if len(q.Where) != tt.conditions {
			t.Errorf("NewQuery(%q): %d where conditions, want %d", tt.query, len(q.Where), tt.conditions)
		}
		var matches string
		for _, n := range []string{"1", "2", "3"} {
			if q.WhereClause(map[string]string{"n": n}) {
				matches += n
			}
		}
		if matches != tt.matches {
			t.Errorf("%q matches the lines %q, want %q", tt.query, matches, tt.matches)
		}
	}
}

// TestRepeatedWhereClauseErrors checks that each of several where clauses is
// checked on its own: a valid one does not make up for a broken one.
func TestRepeatedWhereClauseErrors(t *testing.T) {
	for query, want := range map[string]string{
		"select n where n == 1 where limit 5":    "after 'where'",
		"select n where limit 5 where n == 1":    "after 'where'",
		"select n where n == 1 where n ==":       "Not enough arguments",
		"select n where n == 1 and where n == 2": "after 'and'",
	} {
		if _, err := NewQuery(query, logging.NopLogger{}); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("NewQuery(%q) error = %v, want one containing %q", query, err, want)
		}
	}
}
