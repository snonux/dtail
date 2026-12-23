package jobs

import (
	"strings"
	"unicode"

	"github.com/mimecast/dtail/internal/mapr"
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

// outfilePath returns the path of the file a job writes for its Outfile,
// which may be written in query syntax (see queryWithOutfile): the path the
// query's own parser reads. The scheduler looks for this file to know whether
// the job already ran, and for conflicts between jobs.
func outfilePath(outfile string) string {
	query, err := mapr.NewQuery(queryWithOutfile("select count(x)", outfile), nil)
	if err != nil || !query.HasOutfile() {
		return outfile // the job's client reports the invalid query
	}
	return query.Outfile.FilePath
}
