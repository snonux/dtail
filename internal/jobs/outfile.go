package jobs

import (
	"strings"
	"unicode"
)

// queryWithOutfile returns the query of a job with the outfile clause for its
// Outfile appended. A path with blanks or commas is quoted: without quotes
// the query parser splits it there and rejects the query, so that the job
// failed on every run. An Outfile the job's owner already wrote in query
// syntax, with quotes or the append mode word, is taken as it is.
func queryWithOutfile(query, outfile string) string {
	splits := strings.ContainsFunc(outfile, func(r rune) bool {
		return r == ',' || unicode.IsSpace(r)
	})
	if splits && !strings.Contains(outfile, `"`) && !strings.HasPrefix(outfile, "append ") {
		outfile = `"` + outfile + `"`
	}
	return query + " outfile " + outfile
}
