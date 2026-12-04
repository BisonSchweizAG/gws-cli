package cmd

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/spf13/cobra"

	"github.com/bisonschweizag/gws-cli/internal/script"
	"github.com/bisonschweizag/gws-cli/internal/types"
)

func TestFormatDate(t *testing.T) {
	if got := formatDate(nil); got != "" {
		t.Errorf("formatDate(nil) = %q, want empty", got)
	}
	zero := time.Time{}
	if got := formatDate(&zero); got != "" {
		t.Errorf("formatDate(zero) = %q, want empty", got)
	}
	// Noon UTC stays on the same calendar day in every common time zone.
	date := time.Date(2025, time.January, 2, 12, 0, 0, 0, time.UTC)
	if got, want := formatDate(&date), "02.01.2025"; got != want {
		t.Errorf("formatDate() = %q, want %q", got, want)
	}
}

func TestTransposeTable(t *testing.T) {
	header := table.Row{"NAME", "STATE"}
	rows := []table.Row{{"alpha", "running"}, {"beta"}}
	gotHeader, gotRows := transposeTable(header, rows, []string{"first", ""})
	wantHeader := table.Row{"", "first", "2"}
	wantRows := []table.Row{{"NAME", "alpha", "beta"}, {"STATE", "running", ""}}
	if !reflect.DeepEqual(gotHeader, wantHeader) {
		t.Errorf("transposed header = %v, want %v", gotHeader, wantHeader)
	}
	if len(gotRows) != len(wantRows) {
		t.Fatalf("transposed rows = %v, want %v", gotRows, wantRows)
	}
	for i := range wantRows {
		if !reflect.DeepEqual(gotRows[i], wantRows[i]) {
			t.Errorf("transposed row %d = %v, want %v", i, gotRows[i], wantRows[i])
		}
	}
}

func TestReconnectOptions(t *testing.T) {
	previousX11, previousSSHConfig, previousName := flagForwardX11, flagUseSSHConfig, flagSSHConfigName
	t.Cleanup(func() {
		flagForwardX11, flagUseSSHConfig, flagSSHConfigName = previousX11, previousSSHConfig, previousName
	})
	cmd := &cobra.Command{}
	cmd.Flags().String("name", "", "")
	if err := cmd.Flags().Set("name", "named-host"); err != nil {
		t.Fatal(err)
	}
	flagUseSSHConfig = false
	if _, err := reconnectOptions(cmd); err == nil {
		t.Fatal("reconnectOptions() accepted --name without --use-ssh-config")
	}
	flagUseSSHConfig, flagForwardX11, flagSSHConfigName = true, true, "named-host"
	got, err := reconnectOptions(cmd)
	if err != nil {
		t.Fatalf("reconnectOptions() error = %v", err)
	}
	if !got.UseSSHConfig || !got.ForwardX11 || got.SSHConfigHost != "named-host" {
		t.Errorf("reconnectOptions() = %+v, want enabled options and named host", got)
	}
}

func TestDefaultConfigDir(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	got, err := defaultConfigDir()
	if err != nil {
		t.Fatalf("defaultConfigDir() error = %v", err)
	}
	if want := filepath.Join(home, types.ConfigDir); got != want {
		t.Errorf("defaultConfigDir() = %q, want %q", got, want)
	}
}

func TestHandleSSHConfigInclude(t *testing.T) {
	previous := flagUpdateSSHConfig
	t.Cleanup(func() { flagUpdateSSHConfig = previous })
	home := t.TempDir()
	t.Setenv("HOME", home)
	cmd := &cobra.Command{}
	var stderr bytes.Buffer
	cmd.SetErr(&stderr)

	flagUpdateSSHConfig = false
	if err := handleSSHConfigInclude(cmd); err != nil {
		t.Fatalf("handleSSHConfigInclude(check) error = %v", err)
	}
	if !strings.Contains(stderr.String(), script.SSHConfigIncludeDirective) {
		t.Errorf("warning = %q, want include directive", stderr.String())
	}
	configPath := filepath.Join(home, ".ssh", "config")
	if _, err := os.Stat(configPath); !os.IsNotExist(err) {
		t.Fatalf("check unexpectedly created ssh config (stat error %v)", err)
	}

	flagUpdateSSHConfig = true
	if err := handleSSHConfigInclude(cmd); err != nil {
		t.Fatalf("handleSSHConfigInclude(update) error = %v", err)
	}
	data, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatalf("reading ssh config: %v", err)
	}
	if !strings.Contains(string(data), script.SSHConfigIncludeDirective) {
		t.Errorf("ssh config = %q, want include directive", data)
	}
}

func TestWarnMissingDisplay(t *testing.T) {
	previous := flagForwardX11
	t.Cleanup(func() { flagForwardX11 = previous })
	t.Setenv("DISPLAY", "")
	flagForwardX11 = true
	cmd := &cobra.Command{}
	var stderr bytes.Buffer
	cmd.SetErr(&stderr)
	warnMissingDisplay(cmd)
	if runtime.GOOS == "windows" && !strings.Contains(stderr.String(), "DISPLAY is not set") {
		t.Errorf("warning = %q, want DISPLAY warning", stderr.String())
	}
	if runtime.GOOS != "windows" && stderr.Len() != 0 {
		t.Errorf("warning on non-Windows = %q, want empty", stderr.String())
	}
}
