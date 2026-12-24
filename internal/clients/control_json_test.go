package clients

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mimecast/dtail/internal/clients/connectors"
	"github.com/mimecast/dtail/internal/config"
	"github.com/mimecast/dtail/internal/logging"
	"github.com/mimecast/dtail/internal/mapr"
	"github.com/mimecast/dtail/internal/omode"
	"github.com/mimecast/dtail/internal/protocol"
)

// runControlLines runs the JSON control loop of a client with args over
// the request lines and returns the decoded lines it wrote and whether it
// ended the session.
func runControlLines(t *testing.T, args config.Args, requests ...string) (lines []map[string]any, quit bool) {
	t.Helper()
	var out bytes.Buffer
	c := &baseClient{Args: args, control: &controlWriter{}}
	c.control.open(&out)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ended := false
	if err := c.runJSONControl(ctx, func() { ended = true }, strings.NewReader(strings.Join(requests, "\n"))); err != nil {
		t.Fatalf("control loop: %v", err)
	}
	for _, line := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		var decoded map[string]any
		if err := json.Unmarshal([]byte(line), &decoded); err != nil {
			t.Fatalf("control output line %q: %v", line, err)
		}
		lines = append(lines, decoded)
	}
	return lines, ended
}

// TestControlLoopAnswersEveryRequest checks the loop of the JSON control
// channel: the ready event first, then exactly one response per request
// with the request's id, also for a request that is rejected (one with
// anything after its JSON object is not run, whatever its command), and
// the end of the session at quit, after which nothing is handled.
func TestControlLoopAnswersEveryRequest(t *testing.T) {
	lines, quit := runControlLines(t, config.Args{Mode: omode.MapClient, QueryBuilder: true},
		`{"id":1,"cmd":"help"}`,
		``,
		`{"id":"two","cmd":"show"}`,
		`{"id":3,"cmd":"nope"}`,
		`not json`,
		`{"id":5}`,
		`{"id":6,"cmd":"tail"}`,
		`{"id":7,"cmd":"reload"}`,
		`{"id":8,"cmd":"fields","tabel":"STATS"}`,
		`{"id":11,"cmd":"show"}]`,
		`{"id":12,"cmd":"quit"}}`,
		`{"id":13,"cmd":"quit"} {"id":14,"cmd":"quit"}`,
		`{"id":15,"cmd":"quit"},`,
		`{"id":16,"cmdd":"quit"}]`,
		"{\"id\":17,\"cmd\":\"show\"} \t",
		`{"id":9,"cmd":"quit"}`,
		`{"id":10,"cmd":"show"}`)
	if !quit {
		t.Fatal("quit did not end the session")
	}
	if len(lines) != 16 {
		t.Fatalf("%d lines, want the ready event and 15 responses: %v", len(lines), lines)
	}
	ready := lines[0]
	if ready["event"] != "ready" || ready["protocol"] != float64(controlProtocol) || ready["workload"] != "builder" ||
		strings.Contains(toJSON(t, ready["commands"]), `"tail"`) {
		t.Fatalf("ready event: %v", ready)
	}
	wantIDs := []any{float64(1), "two", float64(3), nil, float64(5), float64(6), float64(7), float64(8),
		float64(11), float64(12), float64(13), float64(15), float64(16), float64(17), float64(9)}
	wantOK := []bool{true, true, false, false, false, false, false, false,
		false, false, false, false, false, true, true}
	const trailing = "invalid request, expected one JSON object per line: unexpected data after the JSON object"
	// A misspelt field is rejected, with the request's id, not ignored.
	wantErrors := []string{"", "", `unknown command "nope"`, "invalid request", `no "cmd"`, `no "tail" command`,
		`reload requires "args"`, `unknown field "tabel"`,
		trailing, trailing, trailing, trailing, `unknown field "cmdd"`, "", ""}
	for i, response := range lines[1:] {
		reason, _ := response["error"].(string)
		if response["id"] != wantIDs[i] || response["ok"] != wantOK[i] || !strings.Contains(reason, wantErrors[i]) ||
			(wantErrors[i] == "") != (reason == "") {
			t.Errorf("response %d = %v, want id %v ok %v error %q", i+1, response, wantIDs[i], wantOK[i], wantErrors[i])
		}
	}
	help := toJSON(t, lines[1]["result"])
	for _, want := range []string{`"fields":`, `"complete":`, `"quit":"end the session"`, `"text":"`} {
		if !strings.Contains(help, want) {
			t.Errorf("help lacks %s: %s", want, help)
		}
	}
	if state := toJSON(t, lines[2]["result"]); !strings.Contains(state, `"workload":"builder"`) ||
		!strings.Contains(state, `"paused":false`) {
		t.Errorf("state: %s", state)
	}
}

// TestControlPauseAndResume checks that pause and resume drive the output
// pause, which show reports, and that a rejected request (a reload with an
// unknown flag) leaves the output paused.
func TestControlPauseAndResume(t *testing.T) {
	lines, _ := runControlLines(t, config.Args{Mode: omode.TailClient},
		`{"id":1,"cmd":"pause"}`, `{"id":2,"cmd":"show"}`, `{"id":3,"cmd":"reload","args":["--bogus"]}`,
		`{"id":4,"cmd":"show"}`, `{"id":5,"cmd":"resume"}`, `{"id":6,"cmd":"show"}`)
	if lines[3]["ok"] != false {
		t.Fatalf("reload with an unknown flag: %v", lines[3])
	}
	var got []string
	for _, i := range []int{1, 2, 4, 5, 6} {
		got = append(got, toJSON(t, lines[i]["result"].(map[string]any)["paused"]))
	}
	if want := []string{"true", "true", "true", "false", "false"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("paused = %v, want %v", got, want)
	}
}

func toJSON(t *testing.T, value any) string {
	t.Helper()
	encoded, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return string(encoded)
}

// TestControlWriter checks that lines written before the writer has its
// target are dropped, and that a line is one JSON value with <, > and &
// left as they are.
func TestControlWriter(t *testing.T) {
	writer := &controlWriter{}
	writer.write(controlResponse{OK: true})
	var out bytes.Buffer
	writer.open(&out)
	writer.write(controlResponse{ID: json.RawMessage(`7`), Error: `a < b && "c" > d`})
	if want := `{"id":7,"ok":false,"error":"a < b && \"c\" > d"}` + "\n"; out.String() != want {
		t.Fatalf("written %q, want %q", out.String(), want)
	}
	var none *controlWriter
	none.write(controlResponse{})
}

// TestNewControlResult checks the rows a result passes on: the query's
// limit, or controlResultMaxRows without one, with the total kept.
func TestNewControlResult(t *testing.T) {
	rows := make([][]string, controlResultMaxRows+5)
	for i := range rows {
		rows[i] = []string{"x"}
	}
	table := mapr.ResultTable{Columns: []string{"count($line)"}, Rows: rows}
	for query, want := range map[string]int{
		"select count($line)":         controlResultMaxRows,
		"select count($line) limit 3": 3,
	} {
		parsed, err := mapr.NewQuery(query, logging.NopLogger{})
		if err != nil {
			t.Fatal(err)
		}
		result := newControlResult(parsed, table, true)
		if len(result.Rows) != want || result.RowsTotal != len(rows) || !result.Truncated || !result.Final {
			t.Errorf("%s: %d rows of %d, truncated %v", query, len(result.Rows), result.RowsTotal, result.Truncated)
		}
	}
	parsed, err := mapr.NewQuery("select count($line)", logging.NopLogger{})
	if err != nil {
		t.Fatal(err)
	}
	if empty := toJSON(t, newControlResult(parsed, mapr.ResultTable{Columns: []string{"count($line)"}}, false)); !strings.Contains(empty, `"rows":[]`) {
		t.Errorf("empty result: %s", empty)
	}
}

// TestNewControlFields checks the catalog as the fields command returns it:
// everything, or one table (matched ignoring case) with the $variables of
// its lines only, and the note of an empty catalog.
func TestNewControlFields(t *testing.T) {
	now := time.Unix(1000, 0)
	snap := catalogSnapshot{
		DefaultLogFormat: "default",
		Servers:          []string{"srv1"},
		Updated:          now.Add(-2 * time.Second),
		Errors:           []catalogError{{Server: "srv1", File: "/x", Error: "probe: no file to read"}},
		Formats: map[string]catalogFormat{"default": {
			Tables: map[string]map[string][]string{"STATS": {"conns": {"1"}}, "ORDERS": {"item": {"pear"}}},
			TableVariables: map[string]map[string][]string{
				"STATS": {"$hostname": {"web1"}}, "ORDERS": {"$hour": {"07"}}},
			Variables: map[string][]string{"$hostname": {"web1"}, "$hour": {"07"}},
		}},
	}
	all := toJSON(t, newControlFields(snap, "", now))
	for _, want := range []string{`"ageSeconds":2`, `"STATS":{"fields":{"conns":["1"]},"variables":{"$hostname":["web1"]}}`,
		`"ORDERS":`, `"errors":[{"server":"srv1","file":"/x","error":"probe: no file to read"}]`,
		`"variables":{"$hostname":["web1"],"$hour":["07"]}`} {
		if !strings.Contains(all, want) {
			t.Errorf("fields lack %s: %s", want, all)
		}
	}
	one := toJSON(t, newControlFields(snap, "orders", now))
	if strings.Contains(one, "STATS") || !strings.Contains(one, `"ORDERS":{"fields":{"item":["pear"]},"variables":{"$hour":["07"]}}`) ||
		strings.Contains(one, `"$hostname"`) {
		t.Errorf("fields of one table: %s", one)
	}
	if missing := newControlFields(snap, "nope", now); len(missing.Formats) != 0 || !strings.Contains(missing.Note, "nope") {
		t.Errorf("fields of a table that is not there: %+v", missing)
	}
	if empty := newControlFields(catalogSnapshot{}, "", now); !strings.Contains(empty.Note, "no server answered") ||
		toJSON(t, empty.Servers) != "[]" {
		t.Errorf("empty catalog: %+v", empty)
	}
}

// TestNewControlListing checks a listing as the list command returns it:
// the names starting with the prefix's last part, with the path a --files
// value takes.
func TestNewControlListing(t *testing.T) {
	listing := pathListing{server: "srv1", truncated: true, entries: []protocol.ProbeEntry{
		{Name: "app.log"}, {Name: "archive", Dir: true}, {Name: "db.log"}}}
	got := newControlListing("/var/log/a", "a", listing)
	want := controlListing{Dir: "/var/log/", Server: "srv1", Truncated: true, Entries: []controlListEntry{
		{Name: "app.log", Path: "/var/log/app.log"}, {Name: "archive", Path: "/var/log/archive", Dir: true}}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("listing = %+v, want %+v", got, want)
	}
	if relative := newControlListing("ap", "ap", listing); relative.Dir != "" || relative.Entries[0].Path != "app.log" {
		t.Fatalf("listing of the working directory: %+v", relative)
	}
}

// TestStatsProgressSink checks that the progress sink of the stats gets
// every changed progress a server reported, and none before one did.
func TestStatsProgressSink(t *testing.T) {
	source := &fakeProgressSource{totals: progressTotals{Servers: 1}}
	s := newTailStats(1, nil, time.Millisecond, nil)
	s.setProgress(source.get, nil)
	var got []int64
	s.progressSink = func(report progressReport) { got = append(got, report.Bytes) }
	s.tickProgress()
	source.totals = totalsOf(10, 100, 1, 1)
	s.tickProgress()
	s.tickProgress()
	source.totals = totalsOf(40, 100, 1, 1)
	s.tickProgress()
	if want := []int64{10, 40}; !reflect.DeepEqual(got, want) {
		t.Fatalf("progress passed on = %v, want %v", got, want)
	}
	event := toJSON(t, newControlProgress(json.RawMessage(`4`), progressReport{progressTotals: totalsOf(40, 100, 1, 1)}))
	if want := `{"event":"progress","id":4,"bytes":40,"total":100,"percent":40,`; !strings.HasPrefix(event, want) {
		t.Fatalf("progress event %s, want prefix %s", event, want)
	}
}

// TestControlCompleteQueryListAndWait covers the handlers that read the
// catalog and wait for the servers, on a session without servers: complete
// completes a query and a control line as Tab does, query rejects a query
// that does not parse and answers the state for none, list answers from
// the cached listing and fails for a directory no server listed, and
// waitHeld waits for its channel, the timeout or the context.
func TestControlCompleteQueryListAndWait(t *testing.T) {
	now := time.Unix(1000, 0)
	prober := &interactiveProber{catalog: newFieldCatalog(), now: func() time.Time { return now },
		connections: func() []connectors.Connector { return nil }, files: func() []string { return []string{"/var/log/app.log"} }}
	prober.catalog.storeListing("srv1", "/var/log/", protocol.ProbeAnswer{Dir: "/var/log/",
		Entries: []protocol.ProbeEntry{{Name: "app.log"}, {Name: "old", Dir: true}}}, now)
	c := &baseClient{Args: config.Args{Mode: omode.TailClient, InteractiveQuery: true}, control: &controlWriter{},
		prober: prober}
	s := &controlSession{client: c, pause: c.newInteractivePause()}
	ctx := context.Background()
	run := func(request controlRequest) (string, error) {
		result, err := s.run(ctx, request)
		return toJSON(t, result), err
	}

	if got, err := run(controlRequest{Cmd: "complete", Query: "sel"}); err != nil ||
		!strings.Contains(got, `"line":"select ","cursor":7,"changed":true`) {
		t.Errorf("complete of a query: %s, %v", got, err)
	}
	if got, err := run(controlRequest{Cmd: "complete", Line: ":rel"}); err != nil || !strings.Contains(got, `"line":":reload "`) {
		t.Errorf("complete of a control line: %s, %v", got, err)
	}
	outside := 99
	if _, err := run(controlRequest{Cmd: "complete", Query: "sel", Cursor: &outside}); err == nil {
		t.Error("complete with a cursor outside the line was accepted")
	}
	if _, err := run(controlRequest{Cmd: "query", Query: "select count("}); err == nil || !strings.Contains(err.Error(), "invalid query") {
		t.Errorf("query that does not parse: %v", err)
	}
	if got, err := run(controlRequest{Cmd: "query"}); err != nil || !strings.Contains(got, `"workload":"tail"`) {
		t.Errorf("query without a query: %s, %v", got, err)
	}
	if got, err := run(controlRequest{Cmd: "list", Prefix: "/var/log/a"}); err != nil ||
		!strings.Contains(got, `"entries":[{"name":"app.log","path":"/var/log/app.log"}],"server":"srv1"`) {
		t.Errorf("list from the cache: %s, %v", got, err)
	}
	if _, err := run(controlRequest{Cmd: "list", Prefix: "/nowhere/"}); err == nil {
		t.Error("list of a directory no server listed succeeded")
	}

	closed := make(chan struct{})
	close(closed)
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if !s.waitHeld(ctx, closed, time.Minute) || s.waitHeld(ctx, nil, time.Minute) ||
		s.waitHeld(ctx, make(chan struct{}), time.Millisecond) || s.waitHeld(cancelled, make(chan struct{}), time.Minute) {
		t.Error("waitHeld: want true for a closed channel only")
	}
}

// TestSinkResults checks the results a client with a result sink passes on
// instead of printing a table: an interim result only with rows and when
// it changed, the final one always, and nothing on the client's output.
func TestSinkResults(t *testing.T) {
	c, logger := newReportTestClient(t, DefaultMode, omode.MapClient, 1)
	var got []controlResult
	c.resultSink = func(result controlResult) { got = append(got, result) }

	report := func(final bool) {
		t.Helper()
		if err := c.reportResults(final); err != nil {
			t.Fatal(err)
		}
	}
	report(false) // no rows yet
	sendReportTestAggregate(t, c, "srv1", 3)
	report(false)
	report(false) // unchanged
	sendReportTestAggregate(t, c, "srv2", 4)
	report(true)
	report(true) // the final result is always passed on

	var rows []string
	for _, result := range got {
		rows = append(rows, fmt.Sprintf("%v final=%v", result.Rows, result.Final))
	}
	want := []string{"[[3]] final=false", "[[7]] final=true", "[[7]] final=true"}
	if !reflect.DeepEqual(rows, want) || got[0].Columns[0] != "count(foo)" || got[0].RowsTotal != 1 {
		t.Fatalf("results passed on = %v (first %+v), want %v", rows, got[0], want)
	}
	if printed := len(logger.tables()); printed != 0 {
		t.Fatalf("%d tables printed next to the result sink", printed)
	}
}

// captureStderr returns what run writes to os.Stderr, where the JSON control
// channel goes by default: a plain-text line there breaks its reader.
func captureStderr(t *testing.T, run func()) string {
	t.Helper()
	file, err := os.Create(filepath.Join(t.TempDir(), "stderr"))
	if err != nil {
		t.Fatal(err)
	}
	stderr := os.Stderr
	os.Stderr = file
	defer func() {
		os.Stderr = stderr
		_ = file.Close()
	}()
	run()
	written, err := os.ReadFile(file.Name())
	if err != nil {
		t.Fatal(err)
	}
	return string(written)
}

// controlTestInput writes a CSV file with the column name and the row beta
// and returns its path.
func controlTestInput(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "input.csv")
	if err := os.WriteFile(path, []byte("name\nbeta\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// runControlQuery runs query over a CSV file as a query request of a
// serverless dmap session with args does, and returns its result and what
// the run wrote to stderr.
func runControlQuery(t *testing.T, args config.Args, query string) (run controlQueryRun, stderr string, err error) {
	t.Helper()
	args.Mode, args.Control, args.InteractiveQuery = omode.MapClient, config.ControlJSON, true
	args.What, args.Serverless, args.ConnectionsPerCPU = controlTestInput(t), true, 1
	c, newErr := NewQueryBuilderClient(args, clientTestRuntimeConfig(), LoggerDependencies{})
	if newErr != nil {
		t.Fatal(newErr)
	}
	stderr = captureStderr(t, func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		run, err = c.runQuery(ctx, args.What, query, nil)
	})
	return run, stderr, err
}

const (
	unknownVariableQuery   = "select $bad logformat csv"
	unknownVariableWarning = "$bad is not a known variable"
)

// TestControlQueryWarnsInItsResult checks that the plan-time warning about a
// query request's $variable is one of the warnings of its result, and that
// the run writes nothing to stderr.
func TestControlQueryWarnsInItsResult(t *testing.T) {
	run, stderr, err := runControlQuery(t, config.Args{}, unknownVariableQuery)
	if err != nil {
		t.Fatal(err)
	}
	if stderr != "" {
		t.Errorf("plain text on the control channel: %q", stderr)
	}
	if len(run.Warnings) != 1 || !strings.Contains(run.Warnings[0], unknownVariableWarning) {
		t.Errorf("warnings = %q, want the unknown variable", run.Warnings)
	}
	if run, _, err = runControlQuery(t, config.Args{}, "select name logformat csv"); err != nil || len(run.Warnings) != 0 {
		t.Errorf("query without a problem: warnings %q, %v", run.Warnings, err)
	}
}

// TestControlSessionWarnsInItsReadyEvent checks that the warnings about the
// command line of a session started with a query are in its ready event with
// a JSON control channel, and on stderr as before without one.
func TestControlSessionWarnsInItsReadyEvent(t *testing.T) {
	newTail := func(args config.Args) (*MaprClient, error) {
		args.RegexInvert = true
		return NewInteractiveTailClient(args, clientTestRuntimeConfig(), LoggerDependencies{})
	}
	newMap := func(args config.Args) (*MaprClient, error) {
		args.Mode = omode.MapClient
		return NewMaprClient(args, clientTestRuntimeConfig(), DefaultMode, LoggerDependencies{})
	}
	for name, test := range map[string]struct {
		create func(config.Args) (*MaprClient, error)
		want   []string
	}{
		"dmap":  {newMap, []string{unknownVariableWarning}},
		"dtail": {newTail, []string{unknownVariableWarning, invertSetAsideNote}},
	} {
		const startWarning = "a warning of the setup"
		for _, control := range []string{"", config.ControlJSON} {
			t.Run(name+"/control="+control, func(t *testing.T) {
				var c *MaprClient
				stderr := captureStderr(t, func() {
					var err error
					c, err = test.create(config.Args{What: "input.csv", Serverless: true, ConnectionsPerCPU: 1,
						InteractiveQuery: true, Control: control, QueryStr: unknownVariableQuery})
					if err != nil {
						t.Fatal(err)
					}
				})
				c.StartWarnings = []string{startWarning}
				ready, _ := json.Marshal(c.controlReadyEvent())
				if !strings.Contains(string(ready), startWarning) {
					t.Errorf("ready event %s lacks the start warning", ready)
				}
				with, without := stderr, string(ready)
				if control == config.ControlJSON {
					with, without = without, with
				}
				for _, want := range test.want {
					if !strings.Contains(with, want) || strings.Contains(without, want) {
						t.Errorf("stderr %q, ready event %s: want %q in only one of them", stderr, ready, want)
					}
				}
				if control == config.ControlJSON && stderr != "" {
					t.Errorf("plain text on the control channel: %q", stderr)
				}
			})
		}
	}
}

// TestControlQueryWritesNoProgressLines checks that a query request of a
// session started with --progress writes no PROGRESS lines to stderr, where
// the control channel is, and still has the read totals in its result; its
// progress goes to the progress events (stats.progressSink).
func TestControlQueryWritesNoProgressLines(t *testing.T) {
	run, stderr, err := runControlQuery(t, config.Args{Progress: true}, "select name logformat csv")
	if err != nil {
		t.Fatal(err)
	}
	if stderr != "" {
		t.Errorf("plain text on the control channel: %q", stderr)
	}
	if run.Read == nil || run.Read.Bytes != int64(len("name\nbeta\n")) || run.Read.Files != 1 {
		t.Errorf("read totals = %+v, want the whole file", run.Read)
	}
}

// TestControlQueryEndsItsStatistics checks that the statistics of a query
// request end with its run, not with the session: no progress is reported once
// the request was answered, and no goroutine stays behind for each request.
func TestControlQueryEndsItsStatistics(t *testing.T) {
	args := config.Args{Mode: omode.MapClient, Control: config.ControlJSON, InteractiveQuery: true,
		What: controlTestInput(t), Serverless: true, ConnectionsPerCPU: 1}
	c, err := NewQueryBuilderClient(args, clientTestRuntimeConfig(), LoggerDependencies{})
	if err != nil {
		t.Fatal(err)
	}
	// The context of the session, which goes on after the request.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var late atomic.Int32
	const runs = 5
	before := runtime.NumGoroutine()
	for range runs {
		var answered atomic.Bool
		if _, err := c.runQuery(ctx, args.What, "select name logformat csv", func(progressReport) {
			if answered.Load() {
				late.Add(1)
			}
		}); err != nil {
			t.Fatal(err)
		}
		answered.Store(true)
	}
	// Past the next progress tick of every run.
	time.Sleep(progressTick + 300*time.Millisecond)
	if got := late.Load(); got != 0 {
		t.Errorf("%d progress reports after the answers", got)
	}
	if left := runtime.NumGoroutine() - before; left >= runs {
		t.Errorf("%d goroutines left by %d requests", left, runs)
	}
}

// TestControlQueryFailsWithItsOutfile checks that a query request whose
// result could not be written to its outfile is an error that names the
// reason, not an empty result, and that one that was written returns the
// path.
func TestControlQueryFailsWithItsOutfile(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(dir, "missing", "report.csv")
	for _, clause := range []string{"outfile ", "outfile append "} {
		run, stderr, err := runControlQuery(t, config.Args{}, "select name logformat csv "+clause+missing)
		if err == nil || !strings.Contains(err.Error(), "no such file or directory") || !strings.Contains(err.Error(), missing) {
			t.Errorf("%s in a missing directory: result %+v, error %v", clause, run, err)
		}
		if stderr != "" {
			t.Errorf("plain text on the control channel: %q", stderr)
		}
	}
	report := filepath.Join(dir, "report.csv")
	run, _, err := runControlQuery(t, config.Args{}, "select name logformat csv outfile "+report)
	if err != nil || !run.Final || run.Outfile != report {
		t.Fatalf("writable outfile: result %+v, error %v", run, err)
	}
	if written, err := os.ReadFile(report); err != nil || string(written) != "name\nbeta\n" {
		t.Fatalf("outfile holds %q, %v", written, err)
	}
}

// TestControlResultEventOfAFailedOutfile checks that a session that runs a
// query emits a final result event with the error when the last result of
// the query can not be written: at the end of the session, when :tail drops
// the query and when a reload replaces an "outfile append" query. An
// interim report that fails emits none: it is tried again.
func TestControlResultEventOfAFailedOutfile(t *testing.T) {
	outfile := filepath.Join(t.TempDir(), "missing", "result.csv")
	for name, end := range map[string]func(*MaprClient){
		"finish":  func(c *MaprClient) { _ = c.finish(nil, 0) },
		"drop":    func(c *MaprClient) { c.dropQuery(2) },
		"replace": func(c *MaprClient) { _ = c.commitSessionSpec(SessionSpec{Query: "select count(foo)"}, 2) },
	} {
		t.Run(name, func(t *testing.T) {
			c := newOutfileTestClient(outfileTestQuery(t, outfile, true), DefaultMode)
			c.mu = newBaseClientMu()
			c.Args = config.Args{Mode: omode.TailClient}
			mergeOutfileTestRow(t, c.session.Snapshot(), 7)
			var out bytes.Buffer
			c.control = &controlWriter{}
			c.control.open(&out)
			c.resultSink = c.emitControlResult

			if err := c.reportResults(false); err == nil || out.Len() != 0 {
				t.Fatalf("interim report: error %v, events %q", err, out.String())
			}
			end(c)
			var event map[string]any
			if err := json.Unmarshal(out.Bytes(), &event); err != nil {
				t.Fatalf("events %q, want one: %v", out.String(), err)
			}
			reason, _ := event["error"].(string)
			if event["event"] != "result" || event["final"] != true || event["outfile"] != nil ||
				!strings.Contains(reason, "no such file or directory") {
				t.Fatalf("event %v, want a final result with the error", event)
			}
		})
	}
}
