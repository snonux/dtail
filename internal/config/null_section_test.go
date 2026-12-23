package config

import (
	"path/filepath"
	"testing"

	"github.com/mimecast/dtail/internal/source"
)

func setupClientConfig(t *testing.T, json string, args *Args) (cfg RuntimeConfig, err error) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	p := filepath.Join(t.TempDir(), "c.json")
	writeTestConfig(t, p, json)
	args.ConfigFile = p
	args.SSHPort = DefaultSSHPort
	args.LogLevel = DefaultLogLevel
	args.ServersStr = "host"
	return SetupRuntime(source.Client, args, nil)
}

func TestPlainModeKeepsDiagnosticsOutOfThePayload(t *testing.T) {
	for _, plain := range []bool{false, true} {
		cfg, err := setupClientConfig(t, `{}`, &Args{Plain: plain})
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Client.PlainOutput != plain {
			t.Errorf("PlainOutput = %t with --plain=%t", cfg.Client.PlainOutput, plain)
		}
	}
}

func TestNullSectionMeansItsDefaults(t *testing.T) {
	want, err := setupClientConfig(t, `{}`, &Args{})
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := setupClientConfig(t, `{"Common": null, "Client": null, "Server": null}`, &Args{})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Common == nil || cfg.Client == nil || cfg.Server == nil {
		t.Fatalf("missing section: %+v", cfg)
	}
	if cfg.Common.SSHPort != want.Common.SSHPort || cfg.Server.MaxConnections != want.Server.MaxConnections ||
		cfg.Client.EditMode != want.Client.EditMode {
		t.Fatal("a null section has other values than a missing one")
	}
}
