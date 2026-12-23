package loggers

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

// fullDiskWriter fails while err is set, as a full disk does.
type fullDiskWriter struct {
	bytes.Buffer
	err error
}

func (w *fullDiskWriter) Write(p []byte) (int, error) {
	if w.err != nil {
		return 0, w.err
	}
	return w.Buffer.Write(p)
}

func TestStdoutRemembersTheFirstWriteErrorAndGoesOn(t *testing.T) {
	full := errors.New("no space left on device")
	sink := &fullDiskWriter{err: full}
	logger := newStdoutWriter(sink)
	fout := newFoutWithSinks(none{}, logger, false)

	fout.Raw("lost\n")
	if err := fout.OutputError(); err != nil {
		t.Fatalf("error %v before anything was written", err)
	}
	fout.Flush()
	if err := fout.OutputError(); !errors.Is(err, full) {
		t.Fatalf("OutputError = %v, want %v", err, full)
	}

	sink.err = nil
	fout.RawBytes([]byte("kept\n"))
	fout.Flush()
	if got := sink.String(); got != "kept\n" {
		t.Fatalf("output after the error = %q, want the later line", got)
	}
	if err := fout.OutputError(); !errors.Is(err, full) {
		t.Fatalf("OutputError = %v after a later success, want the first error", err)
	}

	sink.err = full
	fout.Raw(strings.Repeat("x", 3*stdoutWriterBufSize))
	sink.err = nil
	fout.Log("line")
	fout.Flush()
	if got := sink.String(); !strings.HasSuffix(got, "line\n") {
		t.Fatalf("output = %q, want the line logged after a failed large write", got)
	}
}

func TestStdoutDiagnosticsApartFromPlainOutput(t *testing.T) {
	var payload, diagnostics, terminal bytes.Buffer
	logger := newStdoutWriter(&payload)
	logger.diagnostics = &diagnostics

	logger.Raw("a line\n")
	logger.Log("CLIENT|WARN|trying again")
	logger.LogWithColors("", "CLIENT|ERROR|failed")
	// The payload logged before a diagnostic is written before it.
	if got := payload.String(); got != "a line\n" {
		t.Fatalf("payload = %q", got)
	}
	if got := diagnostics.String(); got != "CLIENT|WARN|trying again\nCLIENT|ERROR|failed\n" {
		t.Fatalf("diagnostics = %q", got)
	}

	// The line editor of an interactive client owns the terminal.
	logger.RedirectOutput(&terminal)
	logger.Log("CLIENT|INFO|connected")
	logger.Flush()
	if got := terminal.String(); got != "CLIENT|INFO|connected\n" {
		t.Fatalf("redirected = %q", got)
	}
}
