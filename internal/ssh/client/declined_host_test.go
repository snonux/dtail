package client

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

func testDeclinedHostKey(t *testing.T) ssh.PublicKey {
	t.Helper()
	public, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	key, err := ssh.NewPublicKey(public)
	if err != nil {
		t.Fatal(err)
	}
	return key
}

// A host answered "no" must not be asked about again at the next reconnect.
func TestDeclinedHostIsAskedAboutOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "known_hosts")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	cb := testKnownHostsCallbackWithLogger(t, path, &recordingLogger{})
	host := testPromptHost()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var questions atomic.Int32
	go func() {
		for {
			select {
			case u := <-cb.unknownCh:
				questions.Add(1)
				u.responseCh <- dontTrustHost
			case <-ctx.Done():
				return
			}
		}
	}()
	for i := 0; i < 3; i++ {
		if err := cb.Wrap(ctx)(host.server, host.remote, host.key); err == nil {
			t.Fatal("trusted")
		}
	}
	if !cb.Untrusted(host.server) {
		t.Fatal("not recorded as untrusted")
	}
	if questions.Load() != 1 {
		t.Fatalf("questions = %d, want 1", questions.Load())
	}
	// Another key of the host is a new question.
	if err := cb.Wrap(ctx)(host.server, host.remote, testDeclinedHostKey(t)); err == nil {
		t.Fatal("trusted")
	}
	if questions.Load() != 2 {
		t.Fatalf("questions = %d after another key, want 2", questions.Load())
	}
}
