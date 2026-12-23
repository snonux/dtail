package connectors

import (
	"errors"
	"testing"
	"time"

	"github.com/mimecast/dtail/internal/omode"
	"github.com/mimecast/dtail/internal/protocol"
	sessionspec "github.com/mimecast/dtail/internal/session"
)

func TestTimeRangeNeedsCapability(t *testing.T) {
	t.Parallel()
	timed := sessionspec.Spec{Mode: omode.GrepClient, Files: []string{"/a"}, Options: "time=base64%MTI6MzA="}
	for _, tc := range []struct {
		name         string
		spec         sessionspec.Spec
		capabilities map[string]bool
		want         error
	}{
		{"supported", timed, map[string]bool{protocol.CapabilityTimeRangeV1: true}, nil},
		{"older server", timed, map[string]bool{protocol.CapabilityJournalV1: true}, ErrTimeRangeUnsupported},
		{"no range", sessionspec.Spec{Mode: omode.GrepClient, Files: []string{"/a"}}, nil, nil},
	} {
		handler := &mockHandler{waitForCapabilities: true, capabilities: tc.capabilities}
		err := requireCapabilities("srv1", handler, tc.spec, 10*time.Millisecond, true)
		if !errors.Is(err, tc.want) {
			t.Errorf("%s: error %v, want %v", tc.name, err, tc.want)
		}
		if reported := handler.serverError != ""; reported != (tc.want != nil) {
			t.Errorf("%s: reported %q", tc.name, handler.serverError)
		}
		if tc.want != nil && (IsTransientConnectError(err) || shouldReportConnectionError(t.Context(), err)) {
			t.Errorf("%s: retried or reported twice", tc.name)
		}
	}
}
