package jobs

import (
	"testing"

	"github.com/mimecast/dtail/internal/mapr"
)

func TestQueryWithOutfile(t *testing.T) {
	const query = "from STATS select count($line) group by $hostname"
	tests := []struct {
		outfile    string
		want       string
		wantAppend bool
	}{
		{outfile: "out/errors.csv", want: "out/errors.csv"},
		{outfile: "out/daily errors.csv", want: "out/daily errors.csv"},
		{outfile: "out/a,b.csv", want: "out/a,b.csv"},
		{outfile: "out/a\tb\u00a0c.csv", want: "out/a\tb\u00a0c.csv"},
		{outfile: "append out/errors.csv", want: "out/errors.csv", wantAppend: true},
		{outfile: `"out/daily errors.csv"`, want: "out/daily errors.csv"},
	}
	for _, tt := range tests {
		t.Run(tt.outfile, func(t *testing.T) {
			parsed, err := mapr.NewQuery(queryWithOutfile(query, tt.outfile), nil)
			if err != nil {
				t.Fatal(err)
			}
			if got := parsed.Outfile; got == nil || got.FilePath != tt.want || got.AppendMode != tt.wantAppend {
				t.Fatalf("got outfile %+v, want path %q, append %v", got, tt.want, tt.wantAppend)
			}
		})
	}
}
