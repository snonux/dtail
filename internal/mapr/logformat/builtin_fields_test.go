package logformat

import (
	"errors"
	"testing"

	"github.com/mimecast/dtail/internal/logging"
	"github.com/mimecast/dtail/internal/mapr"
)

// builtInFieldNames are the names addDefaultFields sets for every built-in
// format, and hostileValue is what the test lines carry under each of them.
const (
	builtInFieldNames = "*,$line,$empty,$hostname,$server,$timezone,$timeoffset"
	hostileValue      = "from-log"
)

// builtInFieldCases are lines (and the csv header) that name every built-in,
// one field DTail does not set for the format ($time) and an ordinary one.
// The quoted csv row takes the parser's second path.
var builtInFieldCases = []struct {
	name, format, header, line string
}{
	{
		name: "generickv", format: "generickv",
		line: "*=from-log|$line=from-log|$empty=from-log|$hostname=from-log|$server=from-log|" +
			"$timezone=from-log|$timeoffset=from-log|$time=noon|name=alice",
	},
	{
		name: "csv", format: "csv", header: builtInFieldNames + ",$time,name",
		line: "from-log,from-log,from-log,from-log,from-log,from-log,from-log,noon,alice",
	},
	{
		name: "csv quoted", format: "csv", header: builtInFieldNames + ",$time,name",
		line: `"from-log",from-log,from-log,from-log,from-log,from-log,from-log,noon,alice`,
	},
	{
		name: "default", format: "default",
		line: defaultFormatLine + "|*=from-log|$line=from-log|$empty=from-log|$hostname=from-log|" +
			"$server=from-log|$timezone=from-log|$timeoffset=from-log|name=alice",
	},
}

// TestLogFieldsKeepBuiltIns makes sure a field or csv column of a line named
// like a built-in cannot replace it, neither with the field plan of a query
// nor without one (as the probe parses), and that every other field, also a
// $-name the format does not set itself, is still read from the line.
func TestLogFieldsKeepBuiltIns(t *testing.T) {
	const queryText = "from . select *,$line,$empty,$hostname,$server,$timezone,$timeoffset,$time,name"
	query, err := mapr.NewQuery(queryText, logging.NopLogger{})
	if err != nil {
		t.Fatalf("NewQuery(%q) error = %v", queryText, err)
	}
	for _, testCase := range builtInFieldCases {
		for plan, planQuery := range map[string]*mapr.Query{"query plan": query, "all fields": nil} {
			t.Run(testCase.name+"/"+plan, func(t *testing.T) {
				fields := parseBuiltInCase(t, testCase.format, planQuery, testCase.header, testCase.line)
				want := map[string]string{
					"*": "*", "$line": testCase.line, "$empty": "",
					"$hostname": "test-host", "$server": "test-host", "name": "alice",
				}
				if testCase.format != "default" {
					want["$time"] = "noon"
				}
				for name, value := range want {
					if got, ok := fields[name]; !ok || got != value {
						t.Errorf("field %q = %q (set: %v), want %q", name, got, ok, value)
					}
				}
				for _, name := range []string{"$timezone", "$timeoffset"} {
					if got, ok := fields[name]; !ok || got == hostileValue {
						t.Errorf("field %q = %q (set: %v), want the server's value", name, got, ok)
					}
				}
			})
		}
	}
}

// TestSetClauseOverridesBuiltIn makes sure protecting the built-ins from the
// line leaves a query free to assign them: set runs after the parser.
func TestSetClauseOverridesBuiltIn(t *testing.T) {
	query, err := mapr.NewQuery("from . select $line set $copy = $line, $line = name", logging.NopLogger{})
	if err != nil {
		t.Fatalf("NewQuery() error = %v", err)
	}
	const line = "$line=from-log|name=alice"
	fields := parseBuiltInCase(t, "generickv", query, "", line)
	if err := query.SetClause(fields); err != nil {
		t.Fatalf("SetClause() error = %v", err)
	}
	if fields["$copy"] != line || fields["$line"] != "alice" {
		t.Errorf("fields = %#v, want $copy the whole line and $line set to alice", fields)
	}
}

// parseBuiltInCase parses line, after the header if there is one, with a new
// parser of the format.
func parseBuiltInCase(t *testing.T, format string, query *mapr.Query, header, line string) map[string]string {
	t.Helper()
	parser, err := NewParserWithHostname(format, query, "test-host")
	if err != nil {
		t.Fatalf("NewParserWithHostname(%q) error = %v", format, err)
	}
	if header != "" {
		if _, headerErr := parser.MakeFields(header, "src"); !errors.Is(headerErr, ErrIgnoreFields) {
			t.Fatalf("header line error = %v, want ErrIgnoreFields", headerErr)
		}
	}
	fields, err := parser.MakeFields(line, "src")
	if err != nil {
		t.Fatalf("MakeFields(%q) error = %v", line, err)
	}
	return fields
}
