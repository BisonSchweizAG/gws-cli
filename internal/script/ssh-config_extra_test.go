package script

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bisonschweizag/gws-cli/internal/types"
)

func TestSSHConfigConvenienceGenerators(t *testing.T) {
	cfg := &types.Config{
		CurrentContextName: "demo",
		Contexts: map[string]*types.Context{
			"demo": {Host: "example.com", Port: 2222, User: "dev"},
		},
	}
	if err := cfg.UseContext("demo"); err != nil {
		t.Fatal(err)
	}
	name, content, err := SSHConfig(cfg, "")
	if err != nil {
		t.Fatalf("SSHConfig() error = %v", err)
	}
	if name != "gws-demo" || !strings.Contains(string(content), "Host demo") {
		t.Errorf("SSHConfig() = (%q, %q), want default name and host", name, content)
	}

	_, content, err = SSHConfigWithForwardAgent(true)(cfg, "custom")
	if err != nil {
		t.Fatalf("SSHConfigWithForwardAgent() error = %v", err)
	}
	if !strings.Contains(string(content), "ForwardAgent yes") {
		t.Errorf("forward-agent config = %q, want ForwardAgent yes", content)
	}
}

func TestSSHConfigDir(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	got, err := SSHConfigDir()
	if err != nil {
		t.Fatalf("SSHConfigDir() error = %v", err)
	}
	want := filepath.Join(home, ".ssh", "config.d")
	if got != want {
		t.Fatalf("SSHConfigDir() = %q, want %q", got, want)
	}
	if info, err := os.Stat(got); err != nil || !info.IsDir() {
		t.Errorf("SSHConfigDir() directory stat = (%v, %v), want directory", info, err)
	}
}

func TestReconnectConvenienceGenerators(t *testing.T) {
	cfg := &types.Config{
		CurrentContextName: "demo",
		Contexts: map[string]*types.Context{
			"demo": {Host: "example.com", Port: 22, User: "dev"},
		},
	}
	if err := cfg.UseContext("demo"); err != nil {
		t.Fatal(err)
	}
	for _, generate := range []func(*types.Config, string) (string, []byte, error){UnixReconnectSSH, WindowsReconnectSSH} {
		name, content, err := generate(cfg, "")
		if err != nil {
			t.Fatalf("reconnect generator error = %v", err)
		}
		if name == "" || len(content) == 0 {
			t.Errorf("reconnect generator returned (%q, %q), want generated script", name, content)
		}
	}
}

func TestIncludesConfigDir(t *testing.T) {
	for _, tt := range []struct {
		pattern string
		want    bool
	}{
		{pattern: "config.d/*", want: true},
		{pattern: "~/.ssh/config.d/*", want: true},
		{pattern: `C:\Users\me\.ssh\config.d\*`, want: true},
		{pattern: "config/*", want: false},
		{pattern: "config.d", want: false},
	} {
		t.Run(tt.pattern, func(t *testing.T) {
			if got := includesConfigDir(tt.pattern); got != tt.want {
				t.Errorf("includesConfigDir(%q) = %v, want %v", tt.pattern, got, tt.want)
			}
		})
	}
}
