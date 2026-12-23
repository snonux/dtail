package server

import (
	"strings"
	"testing"

	"github.com/mimecast/dtail/internal/config"
	"github.com/mimecast/dtail/internal/source"
)

func TestNewRefusesReadLimitsBelowOne(t *testing.T) {
	for _, n := range []int{0, -1} {
		func() {
			defer func() {
				if r := recover(); r != nil {
					t.Errorf("MaxConcurrentCats=%d panics: %v", n, r)
				}
			}()
			t.Setenv("HOME", t.TempDir())
			cfg, err := config.SetupRuntime(source.Server, &config.Args{ConfigFile: "none", LoggingArgs: config.LoggingArgs{LogLevel: "info"}, SSHArgs: config.SSHArgs{SSHPort: 2222, HostKeyPath: t.TempDir() + "/k"}}, nil)
			if err != nil {
				t.Fatal(err)
			}
			cfg.Server.MaxConcurrentCats = n
			s, err := New(cfg, serverTestLoggers, nil)
			if err == nil {
				t.Errorf("MaxConcurrentCats=%d accepted, slots=%d", n, cap(s.catLimiter))
			} else if !strings.Contains(err.Error(), "MaxConcurrentCats") {
				t.Errorf("error %v does not name the key", err)
			}
		}()
	}
}
