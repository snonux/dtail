package mapr

import (
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/mimecast/dtail/internal/logging"
)

// TestGroupSetResultOrderIsDeterministicWithoutOrderBy is a negative test that
// reproduces the non-determinism bug in result(): when OrderBy is unset, the
// output row order depended on Go's map iteration order, which is intentionally
// randomised per runtime invocation. Two consecutive calls to result() on the
// same GroupSet could return rows in different orders.
//
// The fix collects group keys, sorts them lexicographically before building
// rows, and only then applies SortStable for the OrderBy pass. Ties on OrderBy
// (or no OrderBy) therefore resolve to lexicographic groupKey order rather than
// to random map iteration order.
func TestGroupSetResultOrderIsDeterministicWithoutOrderBy(t *testing.T) {
	t.Parallel()

	// Query with no ORDER BY clause — the bug case where map iteration order
	// was the sole determinant of row order.
	query, err := NewQuery("select count(line) from logs group by host", logging.NopLogger{})
	if err != nil {
		t.Fatalf("Unable to parse query: %v", err)
	}

	groupSet := NewGroupSet(logging.NopLogger{})

	// Insert keys in reverse lexicographic order to ensure the expected sorted
	// order cannot coincide with insertion order.

	for _, host := range []string{"host-z", "host-m", "host-a", "host-b"} {
		set := groupSet.GetSet(host)
		if err := set.Aggregate("count(line)", Count, "1", false); err != nil {
			t.Fatalf("Aggregate failed for %s: %v", host, err)
		}
	}

	// Run result() many times. Before the fix a handful of iterations was
	// enough to observe a different ordering; with the fix every call must
	// return exactly the same lexicographically sorted sequence of groupKeys.
	var firstKeys []string
	const iterations = 50
	for i := range iterations {
		rows, _, err := groupSet.result(query, false)
		if err != nil {
			t.Fatalf("result() iteration %d returned error: %v", i, err)
		}
		if len(rows) != 4 {
			t.Fatalf("Expected 4 rows, got %d on iteration %d", len(rows), i)
		}

		keys := make([]string, len(rows))
		for j, r := range rows {
			keys[j] = r.groupKey
		}

		if i == 0 {
			firstKeys = keys
			// Verify the order is lexicographic (the contract of the fix).
			expected := []string{"host-a", "host-b", "host-m", "host-z"}
			if !reflect.DeepEqual(keys, expected) {
				t.Fatalf("First result not in lexicographic order: got %v, want %v", keys, expected)
			}
			continue
		}

		// Every subsequent call must return the identical key sequence.
		if !reflect.DeepEqual(keys, firstKeys) {
			t.Fatalf("Non-deterministic ordering detected on iteration %d: got %v, want %v", i, keys, firstKeys)
		}
	}
}

// TestGroupSetResultOrderIsDeterministicWithOrderByTies verifies that when
// multiple rows share the same OrderBy value (a tie), the tie-break falls back
// to lexicographic groupKey order rather than to random map iteration order.
// SortStable preserves the relative order of equal elements, so the pre-sort of
// keys guarantees a deterministic tie-break.
func TestGroupSetResultOrderIsDeterministicWithOrderByTies(t *testing.T) {
	t.Parallel()

	// ORDER BY count(line) — all rows will have the same count (1), creating a
	// full tie that must resolve to lexicographic groupKey order.
	query, err := NewQuery("select count(line) from logs group by host order by count(line)", logging.NopLogger{})
	if err != nil {
		t.Fatalf("Unable to parse query: %v", err)
	}

	groupSet := NewGroupSet(logging.NopLogger{})

	// All hosts receive the same count value to force a tie.

	for _, host := range []string{"host-z", "host-m", "host-a", "host-b"} {
		set := groupSet.GetSet(host)
		if err := set.Aggregate("count(line)", Count, "1", false); err != nil {
			t.Fatalf("Aggregate failed for %s: %v", host, err)
		}
	}

	var firstKeys []string
	const iterations = 50
	for i := range iterations {
		rows, _, err := groupSet.result(query, false)
		if err != nil {
			t.Fatalf("result() iteration %d returned error: %v", i, err)
		}
		if len(rows) != 4 {
			t.Fatalf("Expected 4 rows, got %d on iteration %d", len(rows), i)
		}

		keys := make([]string, len(rows))
		for j, r := range rows {
			keys[j] = r.groupKey
		}

		if i == 0 {
			firstKeys = keys
			continue
		}

		if !reflect.DeepEqual(keys, firstKeys) {
			t.Fatalf("Non-deterministic tie-break detected on iteration %d: got %v, want %v", i, keys, firstKeys)
		}
	}
}

// TestGroupSetResultOrdersTextColumn checks that ordering by a column of text
// follows the clause's direction. All text used to tie at the number 0, which
// left the rows in group key order for both directions, so that a limit kept
// the wrong rows.
func TestGroupSetResultOrdersTextColumn(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		// names holds the ordered column of the groups 0, 1, 2, ...
		names      []string
		ascending  []string
		descending []string
	}{
		{"text", []string{"beta", "alpha", "zeta"},
			[]string{"alpha", "beta", "zeta"}, []string{"zeta", "beta", "alpha"}},
		{"numbers are not compared as text", []string{"9", "10", "-1", "2.5"},
			[]string{"-1", "2.5", "9", "10"}, []string{"10", "9", "2.5", "-1"}},
		{"equal numbers keep the group key order", []string{"2.0", "1", "2", "02"},
			[]string{"1", "2.0", "2", "02"}, []string{"2.0", "2", "02", "1"}},
		// Text keeps the place of the number 0 among numbers: below the positive
		// numbers, so rorder lists it before them, and above the negative ones.
		{"text among numbers", []string{"b", "10", "-", "-3", "0", "9", "a"},
			[]string{"-3", "0", "-", "a", "b", "9", "10"},
			[]string{"10", "9", "b", "a", "-", "0", "-3"}},
		// ParseFloat accepts "nan", which as a number compares to nothing and
		// would leave its neighbours unsorted.
		{"nan is text", []string{"zeta", "nan", "alpha"},
			[]string{"alpha", "nan", "zeta"}, []string{"zeta", "nan", "alpha"}},
		{"out of range numbers", []string{"1e999", "5", "-1e999"},
			[]string{"-1e999", "5", "1e999"}, []string{"1e999", "5", "-1e999"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assertNameOrder(t, "rorder", tt.names, tt.ascending)
			assertNameOrder(t, "order", tt.names, tt.descending)
		})
	}
}

// assertNameOrder runs a query with the given order clause over one group per
// name, checks the order of all rows, and that a limit prints the first row.
func assertNameOrder(t *testing.T, clause string, names, want []string) {
	t.Helper()
	query, err := NewQuery("select name from stats group by id "+clause+" by name limit 1", logging.NopLogger{})
	if err != nil {
		t.Fatalf("Unable to parse query: %v", err)
	}
	groupSet := NewGroupSet(logging.NopLogger{})
	for i, name := range names {
		if err := groupSet.GetSet(strconv.Itoa(i)).Aggregate("name", Last, name, false); err != nil {
			t.Fatalf("Aggregate failed for %s: %v", name, err)
		}
	}

	table, err := groupSet.ResultTable(query)
	if err != nil {
		t.Fatalf("ResultTable: %v", err)
	}
	got := make([]string, len(table.Rows))
	for i, row := range table.Rows {
		got[i] = row[0]
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s by name: got %v, want %v", clause, got, want)
	}

	text, _, err := groupSet.Result(query, -1, nil)
	if err != nil {
		t.Fatalf("Result: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(text), "\n")
	if row := strings.TrimSpace(lines[len(lines)-1]); len(lines) != 3 || row != want[0] {
		t.Errorf("%s by name limit 1: got row %q of %d lines, want %q", clause, row, len(lines), want[0])
	}
}
