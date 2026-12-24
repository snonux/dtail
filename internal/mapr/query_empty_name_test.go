package mapr

import (
	"strings"
	"testing"

	"github.com/mimecast/dtail/internal/logging"
)

// TestParseQueryRejectsEmptyNames checks that an empty name in backticks is an
// error wherever a field is named: no field is called that, so a set clause
// put every line into one blank group and a where clause matched nothing,
// both without a word. An empty string literal stays a value. The partial
// analysis marks the empty name unknown.
func TestParseQueryRejectsEmptyNames(t *testing.T) {
	for _, query := range []string{
		"select $v,count(*) set $v = `` group by $v",
		"select a where a ne ``",
		"select a where `` eq a",
		"select a where a == ``",
		"select a where `` > 1",
		"select ``",
		"select a group by ``",
		"select a order by ``",
	} {
		if _, err := NewQuery(query, logging.NopLogger{}); err == nil || !strings.Contains(err.Error(), invalidQuery) {
			t.Errorf("%s: error %v, want an invalid query", query, err)
		}
	}
	for _, query := range []string{`select $v,count(*) set $v = "" group by $v`, `select a where a ne ""`} {
		if _, err := NewQuery(query, logging.NopLogger{}); err != nil {
			t.Errorf("%s: %v", query, err)
		}
	}
}
