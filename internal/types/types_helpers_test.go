package types

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zalando/go-keyring"
	"golang.org/x/oauth2"
)

func TestContextHelpers(t *testing.T) {
	ctx := Context{Host: "localhost", Port: 2222}
	if got, want := ctx.HostAddr(), "localhost:2222"; got != want {
		t.Errorf("HostAddr() = %q, want %q", got, want)
	}
	if got, want := ctx.FormatName("work"), "work"; got != want {
		t.Errorf("FormatName() without icon = %q, want %q", got, want)
	}
	ctx.Icon = "🏠"
	if got, want := ctx.FormatName("work"), "🏠 work"; got != want {
		t.Errorf("FormatName() with icon = %q, want %q", got, want)
	}
}

func TestUseContext(t *testing.T) {
	want := &Context{Host: "example.com", Port: 22}
	cfg := &Config{Contexts: map[string]*Context{"work": want}}
	if err := cfg.UseContext("work"); err != nil {
		t.Fatalf("UseContext(valid) error = %v", err)
	}
	if got := cfg.CurrentContext(); got != want {
		t.Errorf("CurrentContext() = %p, want %p", got, want)
	}
	if err := cfg.UseContext("missing"); err == nil {
		t.Fatal("UseContext(missing) succeeded, want error")
	}
}

func TestDefaultConfigPaths(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	configPath, configDir, userHome := DefaultConfigPaths()
	if got, want := userHome, home; got != want {
		t.Errorf("user home = %q, want %q", got, want)
	}
	if got, want := configDir, filepath.Join(home, ConfigDir); got != want {
		t.Errorf("config dir = %q, want %q", got, want)
	}
	if got, want := configPath, filepath.Join(configDir, ConfigFileName); got != want {
		t.Errorf("config path = %q, want %q", got, want)
	}
}

func TestSaveConfigPreservesUnicode(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	cfg := &Config{
		FilePath: path,
		Contexts: map[string]*Context{
			"home": {Host: "localhost", Port: 22, Icon: "🏠"},
		},
	}
	if err := cfg.SaveConfig(); err != nil {
		t.Fatalf("SaveConfig() error = %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading saved config: %v", err)
	}
	if !strings.Contains(string(data), "🏠") {
		t.Errorf("saved config = %q, want literal emoji", data)
	}
	if got := unescapeYAMLUnicode(`icon: "\U0001F3E0"`); !strings.Contains(got, "🏠") {
		t.Errorf("unescapeYAMLUnicode() = %q, want emoji", got)
	}
	if got := unescapeYAMLUnicode(`literal \\u1234`); got != `literal \\u1234` {
		t.Errorf("unescapeYAMLUnicode(non-U escape) = %q", got)
	}
}

func TestSetToken(t *testing.T) {
	keyring.MockInit()
	home := t.TempDir()
	t.Setenv("HOME", home)
	token := oauth2.Token{AccessToken: "first-token"}
	if err := (*Config)(nil).SetToken(token); err != nil {
		t.Fatalf("nil Config.SetToken() error = %v", err)
	}
	cfg := &Config{Token: &TokenStorage{Token: oauth2.Token{AccessToken: "old-token"}}}
	if err := cfg.SetToken(token); err != nil {
		t.Fatalf("Config.SetToken(new token) error = %v", err)
	}
	if cfg.Token == nil || cfg.Token.Token.AccessToken != token.AccessToken {
		t.Fatalf("Config.Token = %#v, want token %q", cfg.Token, token.AccessToken)
	}
	if err := cfg.SetToken(token); err != nil {
		t.Fatalf("Config.SetToken(unchanged token) error = %v", err)
	}
	if err := SetToken(token); err != nil {
		t.Fatalf("SetToken(new token) error = %v", err)
	}
	if err := SetToken(token); err != nil {
		t.Fatalf("SetToken(unchanged token) error = %v", err)
	}
}
