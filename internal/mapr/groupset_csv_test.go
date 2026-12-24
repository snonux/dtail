package mapr

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/mimecast/dtail/internal/logging"
)

type failingCSVWriter struct {
	err   error
	short bool
}

var _ io.Writer = failingCSVWriter{}

func (w failingCSVWriter) Write(data []byte) (int, error) {
	if w.short {
		return len(data) - 1, nil
	}
	return 0, w.err
}

func TestCSVResultEncoding(t *testing.T) {
	for _, tt := range []struct {
		name   string
		header []string
		values []string
		want   string
	}{
		{"plain", []string{"name", "count(*)"}, []string{"Jane", "1"}, "name,count(*)\nJane,1\n"},
		{"quoted", []string{"last,name", `a"b`, "empty"}, []string{"Smith, Jane", `a"b`, ""}, "\"last,name\",\"a\"\"b\",empty\n\"Smith, Jane\",\"a\"\"b\",\n"},
		{"empty single field", []string{"name"}, []string{""}, "name\n\"\"\n"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			q := &Query{Limit: -1}
			for _, name := range tt.header {
				q.Select = append(q.Select, selectCondition{FieldStorage: name})
			}
			var out strings.Builder
			g := NewGroupSet(logging.NopLogger{})
			if err := g.resultWriteUnformatted(q, []result{{values: tt.values}}, &out, true); err != nil {
				t.Fatal(err)
			}
			if out.String() != tt.want {
				t.Fatalf("CSV = %q, want %q", out.String(), tt.want)
			}
			rows, err := csv.NewReader(strings.NewReader(out.String())).ReadAll()
			if err != nil || !reflect.DeepEqual(rows, [][]string{tt.header, tt.values}) {
				t.Fatalf("decoded rows = %#v, err = %v", rows, err)
			}
		})
	}
}

func TestCSVResultWriteErrors(t *testing.T) {
	writeErr := errors.New("disk full")
	q := &Query{Limit: -1, Select: []selectCondition{{FieldStorage: "name"}}}
	for _, size := range []int{1, 8192} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			// A small record fails on Flush; a large one fails in Write.
			g := NewGroupSet(logging.NopLogger{})
			err := g.resultWriteUnformatted(q, []result{{values: []string{strings.Repeat("x", size)}}}, failingCSVWriter{err: writeErr}, true)
			if !errors.Is(err, writeErr) {
				t.Fatalf("error = %v, want %v", err, writeErr)
			}
		})
	}
	for _, writeHeader := range []bool{false, true} {
		for _, short := range []bool{false, true} {
			wantErr := writeErr
			if short {
				wantErr = io.ErrShortWrite
			}
			g := NewGroupSet(logging.NopLogger{})
			err := g.resultWriteUnformatted(q, []result{{values: []string{""}}}, failingCSVWriter{err: writeErr, short: short}, writeHeader)
			if !errors.Is(err, wantErr) {
				t.Fatalf("single empty field: header=%v short=%v error=%v, want %v", writeHeader, short, err, wantErr)
			}
		}
	}
}

// TestCSVResultRejectsNewlines checks the validation WriteResult does before it
// opens the outfile.
func TestCSVResultRejectsNewlines(t *testing.T) {
	for _, newline := range []string{"\n", "\r", "\r\n"} {
		for _, header := range []bool{false, true} {
			q := &Query{Limit: -1, Select: []selectCondition{{FieldStorage: "name"}}}
			rows := []result{{values: []string{"valid"}}, {values: []string{"bad" + newline + "value"}}}
			if header {
				q.Select[0].FieldStorage += newline
			}
			if err := validateCSVResult(q, rows, true); err == nil || !strings.Contains(err.Error(), "multiline CSV") {
				t.Fatalf("header=%v newline=%q: error=%v", header, newline, err)
			}
		}
	}
	// A limited-out row is not exported and must not block a valid result.
	q := &Query{Limit: 1, Select: []selectCondition{{FieldStorage: "name"}}}
	rows := []result{{values: []string{"valid"}}, {values: []string{"bad\nvalue"}}}
	if err := validateCSVResult(q, rows, true); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	if err := NewGroupSet(logging.NopLogger{}).resultWriteUnformatted(q, rows, &out, true); err != nil {
		t.Fatal(err)
	}
	if out.String() != "name\nvalid\n" {
		t.Fatalf("limited output = %q", out.String())
	}
}

func TestCSVResultAppendAndRejectedPublication(t *testing.T) {
	for _, appendMode := range []bool{false, true} {
		t.Run(fmt.Sprint(appendMode), func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "result.csv")
			q, err := NewQuery("select name,count(*) group by name", logging.NopLogger{})
			if err != nil {
				t.Fatal(err)
			}
			q.Outfile = &Outfile{FilePath: path, AppendMode: appendMode}
			g := NewGroupSet(logging.NopLogger{})
			s := g.GetSet("row")
			s.Samples, s.SValues["name"], s.FValues["count(*)"] = 1, "Smith, Jane", 1
			for range 2 {
				if writeErr := g.WriteResult(q, true); writeErr != nil {
					t.Fatal(writeErr)
				}
			}
			before, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			want := "name,count(*)\n\"Smith, Jane\",1\n"
			if appendMode {
				want += "\"Smith, Jane\",1\n"
			}
			if string(before) != want {
				t.Fatalf("output = %q, want %q", before, want)
			}
			// The sidecar must go on naming the query of the rows in the outfile.
			exported := q.RawQuery
			q.RawQuery = "a later query"
			s.SValues["name"] = "bad\nvalue"
			if writeErr := g.WriteResult(q, true); writeErr == nil || !strings.Contains(writeErr.Error(), "multiline CSV") {
				t.Fatalf("newline export error = %v", writeErr)
			}
			after, err := os.ReadFile(path)
			if err != nil || string(after) != string(before) {
				t.Fatalf("failed export changed destination: %q, err %v", after, err)
			}
			if sidecar, err := os.ReadFile(path + ".query"); err != nil || string(sidecar) != exported {
				t.Fatalf("failed export changed query file: %q, want %q, err %v", sidecar, exported, err)
			}
			for _, tmp := range []string{path + ".tmp", path + ".query.tmp"} {
				if _, err := os.Stat(tmp); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("failed export left temporary file %s: %v", tmp, err)
				}
			}
		})
	}
}

// TestCSVAppendSeparatesRecords checks that appended rows start a record of
// their own whether or not the outfile ends in a newline (a hand-written file,
// or one another tool wrote, may not), and that a result which appends nothing
// leaves the outfile alone.
func TestCSVAppendSeparatesRecords(t *testing.T) {
	for _, tt := range []struct {
		name     string
		existing string
		rows     []string
		want     string
		records  [][]string
		wantErr  bool
	}{
		{"final newline", "name\nold\n", []string{"alpha", "beta"}, "name\nold\nalpha\nbeta\n",
			[][]string{{"name"}, {"old"}, {"alpha"}, {"beta"}}, false},
		{"no final newline", "name\nold", []string{"alpha", "beta"}, "name\nold\nalpha\nbeta\n",
			[][]string{{"name"}, {"old"}, {"alpha"}, {"beta"}}, false},
		{"header only", "name", []string{"alpha"}, "name\nalpha\n",
			[][]string{{"name"}, {"alpha"}}, false},
		{"empty single field", "name\nold", []string{""}, "name\nold\n\"\"\n",
			[][]string{{"name"}, {"old"}, {""}}, false},
		{"empty file", "", []string{"alpha"}, "name\nalpha\n",
			[][]string{{"name"}, {"alpha"}}, false},
		{"no new rows", "name\nold", nil, "name\nold",
			[][]string{{"name"}, {"old"}}, false},
		{"header only, no new rows", "name", nil, "name",
			[][]string{{"name"}}, false},
		{"rejected row", "name\nold", []string{"bad\nvalue"}, "name\nold",
			[][]string{{"name"}, {"old"}}, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "result.csv")
			if err := os.WriteFile(path, []byte(tt.existing), 0o600); err != nil {
				t.Fatal(err)
			}
			q, err := NewQuery("select name group by name rorder by name", logging.NopLogger{})
			if err != nil {
				t.Fatal(err)
			}
			q.Outfile = &Outfile{FilePath: path, AppendMode: true}
			g := NewGroupSet(logging.NopLogger{})
			for _, name := range tt.rows {
				s := g.GetSet(name)
				s.Samples, s.SValues["name"] = 1, name
			}
			if writeErr := g.WriteResult(q, true); (writeErr != nil) != tt.wantErr {
				t.Fatalf("WriteResult error = %v, want error %v", writeErr, tt.wantErr)
			}
			got, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			records, err := csv.NewReader(strings.NewReader(string(got))).ReadAll()
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != tt.want || !reflect.DeepEqual(records, tt.records) {
				t.Fatalf("outfile = %q (records %q), want %q", got, records, tt.want)
			}
		})
	}
}

type warnCountingLogger struct {
	logging.NopLogger
	warnings int
}

func (l *warnCountingLogger) Warn(...any) string {
	l.warnings++
	return ""
}

// TestCSVAppendToUnreadableOutfile checks that a result is still appended to an
// outfile that may be written but not read, whose end cannot be checked.
func TestCSVAppendToUnreadableOutfile(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads files whatever their mode")
	}
	path := filepath.Join(t.TempDir(), "result.csv")
	if err := os.WriteFile(path, []byte("name\nold\n"), 0o200); err != nil {
		t.Fatal(err)
	}
	q, err := NewQuery("select name group by name", logging.NopLogger{})
	if err != nil {
		t.Fatal(err)
	}
	q.Outfile = &Outfile{FilePath: path, AppendMode: true}
	logger := &warnCountingLogger{}
	g := NewGroupSet(logger)
	s := g.GetSet("alpha")
	s.Samples, s.SValues["name"] = 1, "alpha"
	if writeErr := g.WriteResult(q, true); writeErr != nil {
		t.Fatal(writeErr)
	}
	if chmodErr := os.Chmod(path, 0o600); chmodErr != nil {
		t.Fatal(chmodErr)
	}
	got, err := os.ReadFile(path)
	if err != nil || string(got) != "name\nold\nalpha\n" {
		t.Fatalf("outfile = %q, err %v", got, err)
	}
	if logger.warnings != 1 {
		t.Fatalf("%d warnings, want 1", logger.warnings)
	}
}

// TestCSVResultFailedCommit checks that an export which cannot write one of its
// two files leaves the other one alone. A directory in the place of a file
// makes the write fail for every user, root included.
func TestCSVResultFailedCommit(t *testing.T) {
	for _, appendMode := range []bool{false, true} {
		for blocked, kept := range map[string]string{"": ".query", ".query": ""} {
			t.Run(fmt.Sprintf("append=%v blocked=PATH%s", appendMode, blocked), func(t *testing.T) {
				path := filepath.Join(t.TempDir(), "result.csv")
				if err := os.Mkdir(path+blocked, 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path+kept, []byte("earlier\n"), 0o600); err != nil {
					t.Fatal(err)
				}
				q, err := NewQuery("select name group by name", logging.NopLogger{})
				if err != nil {
					t.Fatal(err)
				}
				q.Outfile = &Outfile{FilePath: path, AppendMode: appendMode}
				g := NewGroupSet(logging.NopLogger{})
				s := g.GetSet("alpha")
				s.Samples, s.SValues["name"] = 1, "alpha"
				if writeErr := g.WriteResult(q, true); writeErr == nil {
					t.Fatal("export over a directory succeeded")
				}
				if got, err := os.ReadFile(path + kept); err != nil || string(got) != "earlier\n" {
					t.Fatalf("failed export changed PATH%s: %q, err %v", kept, got, err)
				}
				for _, tmp := range []string{path + ".tmp", path + ".query.tmp"} {
					if _, err := os.Stat(tmp); !errors.Is(err, os.ErrNotExist) {
						t.Fatalf("failed export left temporary file %s: %v", tmp, err)
					}
				}
			})
		}
	}
}
