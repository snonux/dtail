package server

import (
	"testing"
	"time"

	"github.com/mimecast/dtail/internal/logging"
	gossh "golang.org/x/crypto/ssh"
)

func TestCheckKeyOptions(t *testing.T) {
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		options []string
		remote  string
		allowed bool
	}{
		{options: nil, allowed: true},
		{options: []string{"restrict", "no-pty", "No-Port-Forwarding", `environment="A=b"`}, allowed: true},
		{options: []string{`expiry-time="20200101"`}},
		{options: []string{`expiry-time="20261224"`}, allowed: true},
		{options: []string{`expiry-time="202612231200Z"`}},
		{options: []string{`expiry-time="20261223120001Z"`}, allowed: true},
		{options: []string{`expiry-time="20261224"`, `expiry-time="20200101"`}},
		{options: []string{`expiry-time="soon"`}},
		{options: []string{`expiry-time="20271224ZZ"`}},
		{options: []string{`from="10.0.0.1"`}, allowed: true},
		{options: []string{`FROM="10.0.0.1"`}, remote: "[::ffff:10.0.0.1]:99", allowed: true},
		{options: []string{`from="10.0.0.2"`}},
		{options: []string{`from="10.0.0.2,10.0.*"`}, allowed: true},
		{options: []string{`from="10.0.0.?"`}, allowed: true},
		{options: []string{`from="10.0.0.?"`}, remote: "10.0.0.12:1"},
		{options: []string{`from="10.0.0.0/24"`}, allowed: true},
		{options: []string{`from="10.0.1.0/24"`}},
		{options: []string{`from="2001:db8::/32"`}, remote: "[2001:db8::1]:22", allowed: true},
		{options: []string{`from="*,!10.0.0.1"`}},
		{options: []string{`from="!10.0.0.1,*"`}},
		{options: []string{`from="!10.0.0.2"`}},
		{options: []string{`from="*,!10.0.0.0/99"`}},
		{options: []string{`from="host.example.org"`}},
		{options: []string{`from="*"`}, remote: "pipe"},
		{options: []string{"restrict", `command="/usr/bin/rrsync /backup"`}},
		{options: []string{"cert-authority"}},
		{options: []string{"verify-required"}},
		{options: []string{"some-new-option"}},
	} {
		if tc.remote == "" {
			tc.remote = "10.0.0.1:4711"
		}
		if err := checkKeyOptions(tc.options, tc.remote, now); (err == nil) != tc.allowed {
			t.Errorf("options %q from %s: error %v, want allowed %t", tc.options, tc.remote, err, tc.allowed)
		}
	}
}

func TestVerifyAuthorizedKeysHonoursOptions(t *testing.T) {
	key := testPublicKey(t, 7)
	line := string(gossh.MarshalAuthorizedKey(key))
	expired := `expiry-time="20200101" ` + line
	for _, tc := range []struct {
		name, keys string
		allowed    bool
	}{
		{"expired", expired, false},
		{"confined to a command", `restrict,command="/usr/bin/rrsync /backup" ` + line, false},
		{"certificate authority", "cert-authority " + line, false},
		{"no terminal", "no-pty " + line, true},
		{"a second entry without restriction", expired + line, true},
		{"a second entry with a restriction", line + expired, true},
	} {
		_, err := verifyAuthorizedKeys(testServerUser(t), []byte(tc.keys), key, logging.NopLogger{})
		if (err == nil) != tc.allowed {
			t.Errorf("%s: error %v, want allowed %t", tc.name, err, tc.allowed)
		}
	}
}
