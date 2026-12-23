package profile

import (
	"testing"

	"github.com/mimecast/dtail/internal/mapr"
	"github.com/mimecast/dtail/internal/mapr/logformat"
)

// TestCSVQueriesUseColumns checks that the csv workloads read columns of the
// generated file, which are no $variables.
func TestCSVQueriesUseColumns(t *testing.T) {
	for _, text := range []string{quickCSVQuery, fullCSVQuery} {
		query, err := mapr.NewQuery(text, nil)
		if err != nil {
			t.Fatal(err)
		}
		if warnings := logformat.PlanVariableWarnings(query, "csv"); len(warnings) > 0 {
			t.Errorf("%s: %v", text, warnings)
		}
	}
}
