package mapr

import (
	"slices"
	"strings"
	"testing"

	"github.com/mimecast/dtail/internal/logging"
)

// TestNewQueryRejectsMalformedSetFunctions checks that a set value that looks
// like a function call but is none is rejected. Only values ending in ")" used
// to be parsed as calls, so maskdigits(id and maskdigits(id)junk were names of
// fields no line has, and every line got the misspelling as its value.
// AnalyzePartial must mark each value as rejected, too.
func TestNewQueryRejectsMalformedSetFunctions(t *testing.T) {
	for value, want := range map[string]string{
		"maskdigits(id":              "unclosed '('",
		"maskdigits(":                "unclosed '('",
		"md5sum(maskdigits(id)":      "unclosed '('",
		"maskdigits(id)junk":         "FUNCTION(FIELD)",
		"md5sum(maskdigits(id))junk": "FUNCTION(FIELD)",
		"md5sum(maskdigits(id)junk)": "FUNCTION(FIELD)",
		"maskdigits(id)(name)":       "unexpected ')'",
		"maskdigits(id))":            "unable to parse function",
		"id)junk":                    "unexpected ')'",
		"maskdigits()":               "missing field",
		"md5sum(maskdigits())":       "missing field",
		"sha1(id)":                   "unknown function 'sha1'",
		"(id)":                       "unable to parse function",
	} {
		query := "select $v set $v = " + value
		q, err := NewQuery(query, logging.NopLogger{})
		if err == nil {
			t.Errorf("NewQuery(%q) = %v, want an error", query, q)
		} else if !strings.Contains(err.Error(), want) {
			t.Errorf("NewQuery(%q) error = %q, want it to contain %q", query, err, want)
		}
		if !slices.ContainsFunc(AnalyzePartial(query+" ").Tokens, func(tok PartialToken) bool {
			return tok.Kind == TokenUnknown && tok.Text == value
		}) {
			t.Errorf("AnalyzePartial(%q) does not mark %q as unknown", query, value)
		}
	}
}

// TestSetFunctionsAndEscapedNames checks the values that stay valid: function
// calls, nested ones, fields escaped with backticks and strings, both of which
// may look like a (malformed) call.
func TestSetFunctionsAndEscapedNames(t *testing.T) {
	for value, want := range map[string]string{
		"maskdigits(id)":         "a.",
		"maskdigits($id)":        "b.",
		"md5sum(maskdigits(id))": "9fbcccf456ef61f9ea007c417297911d",
		"`maskdigits(id`":        "open",
		"`maskdigits(id)junk`":   "junk",
		"`maskdigits()`":         "empty",
		`"maskdigits(id"`:        "maskdigits(id",
		`"maskdigits()"`:         "maskdigits()",
		"id":                     "a1",
	} {
		query := "select $v set $v = " + value
		q, err := NewQuery(query, logging.NopLogger{})
		if err != nil {
			t.Errorf("NewQuery(%q): %v", query, err)
			continue
		}
		fields := map[string]string{"id": "a1", "$id": "b2", "maskdigits(id": "open",
			"maskdigits(id)junk": "junk", "maskdigits()": "empty"}
		if err := q.SetClause(fields); err != nil {
			t.Errorf("SetClause of %q: %v", query, err)
		}
		if fields["$v"] != want {
			t.Errorf("%q: $v = %q, want %q", query, fields["$v"], want)
		}
	}
}
