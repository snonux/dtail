package handlers

import (
	"context"
	"testing"

	"github.com/mimecast/dtail/internal/omode"
)

// TestMakeGlobIDCoversEveryWildcard checks that the source ID of a file has
// all path parts its glob matched, whatever wildcard is used, so that files of
// the same name in different directories can be told apart.
func TestMakeGlobIDCoversEveryWildcard(t *testing.T) {
	command := newReadCommand(newSessionTestHandler("globid-user"), omode.CatClient)
	tests := []struct{ glob, path, want string }{
		{"/srv/*/log.txt", "/srv/app1/log.txt", "app1"},
		{"/srv/app?/log.txt", "/srv/app1/log.txt", "app1"},
		{"/srv/app[12]/log.txt", "/srv/app2/log.txt", "app2"},
		{"/srv/app?/*.txt", "/srv/app2/log.txt", "app2/log.txt"},
		{"/srv/app1/log.txt", "/srv/app1/log.txt", "log.txt"},
	}
	for _, tt := range tests {
		if got := command.makeGlobID(context.Background(), tt.path, tt.glob); got != tt.want {
			t.Errorf("makeGlobID(%q, %q) = %q, want %q", tt.path, tt.glob, got, tt.want)
		}
	}
}
