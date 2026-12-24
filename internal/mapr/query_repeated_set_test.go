package mapr

import (
	"strings"
	"testing"

	"github.com/mimecast/dtail/internal/logging"
)

// TestRepeatedSetClausesAllRun checks that the assignments of every set clause
// run, in the order written, as if they were one clause: a later clause used
// to replace the earlier ones, whose variables then came out empty.
func TestRepeatedSetClausesAllRun(t *testing.T) {
	for _, tt := range []struct{ query, want string }{
		{"select $a,$b set $a = 1 set $b = 2", "1 2"},
		{"select $a,$b set $a = 1, $b = 2", "1 2"},
		{"set $a = n select $a,$b group by $b SET $b = $a limit 5", "7 7"},
		// The later assignment of a variable wins, as within one clause.
		{"select $a,$b set $a = 1 $b = 3 set $a = 2", "2 3"},
	} {
		q, err := NewQuery(tt.query, logging.NopLogger{})
		if err != nil {
			t.Errorf("NewQuery(%q): %v", tt.query, err)
			continue
		}
		fields := map[string]string{"n": "7"}
		if err := q.SetClause(fields); err != nil {
			t.Errorf("%q: SetClause: %v", tt.query, err)
		}
		if got := fields["$a"] + " " + fields["$b"]; got != tt.want {
			t.Errorf("%q sets %q, want %q", tt.query, got, tt.want)
		}
	}
}

// TestRepeatedSetClauseErrors checks that each of several set clauses is
// checked on its own: a valid one does not make up for a broken one.
func TestRepeatedSetClauseErrors(t *testing.T) {
	for query, want := range map[string]string{
		"select $a set $a = 1 set limit 5": "after 'set'",
		"select $a set limit 5 set $a = 1": "after 'set'",
		"select $a set $a = 1 set $b =":    "Not enough arguments",
	} {
		if _, err := NewQuery(query, logging.NopLogger{}); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("NewQuery(%q) error = %v, want one containing %q", query, err, want)
		}
	}
}
