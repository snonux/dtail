package cli

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

type outputErrorRuntime struct {
	clientRuntime
	err error
}

func (r outputErrorRuntime) OutputError() error { return r.err }

func TestStatusOfOutput(t *testing.T) {
	full := errors.New("no space left on device")
	for _, tc := range []struct {
		err          error
		status, want int
	}{
		{nil, 0, 0},
		{nil, 1, 1},
		{full, 0, 2},
		{full, 1, 2},
		{full, 3, 3},
	} {
		var stderr bytes.Buffer
		if got := statusOfOutput("dcat", tc.status, outputErrorRuntime{err: tc.err}, &stderr); got != tc.want {
			t.Errorf("status %d with error %v = %d, want %d", tc.status, tc.err, got, tc.want)
		}
		if told := strings.Contains(stderr.String(), "dcat: unable to write the output: no space left"); told != (tc.err != nil) {
			t.Errorf("stderr = %q for error %v", stderr.String(), tc.err)
		}
	}
}
