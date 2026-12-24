package setup

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/bisonschweizag/gws-cli/internal/gcloud"
	"github.com/bisonschweizag/gws-cli/internal/types"
)

func newTestModel(t *testing.T) Model {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	cfg := &types.Config{
		CurrentContextName: "work",
		Contexts: map[string]*types.Context{
			"work": {Host: "localhost", Port: 22022, User: "dev", GCloud: &types.GCloud{}},
		},
	}
	m := InitialModel(cfg)
	setFormValues(&m)
	return m
}

func setFormValues(m *Model) {
	values := map[focusable]string{
		ContextName:    "work",
		Port:           "22022",
		User:           "dev",
		KnownHostsFile: "",
		GcloudProject:  "project-id",
		GcloudAccount:  "",
		GcloudRegion:   "us-central1",
		GcloudCluster:  "cluster",
		GcloudConfig:   "config",
		GcloudName:     "workstation",
	}
	for index, value := range values {
		m.Inputs[index].SetValue(value)
	}
}

func asSetupModel(t *testing.T, model tea.Model) Model {
	t.Helper()
	got, ok := model.(Model)
	if !ok {
		t.Fatalf("model type = %T, want setup.Model", model)
	}
	return got
}

func TestApplyFilter(t *testing.T) {
	m := newTestModel(t)
	m.Step = stepProject
	m.Projects = []gcloud.Project{
		{ID: "z-project", Name: "Zebra"},
		{ID: "alpha", Name: "Alpha Team"},
		{ID: "other", Name: "Other"},
	}
	m.FilterInput.SetValue("ALPHA")
	m = m.applyFilter()
	if len(m.FilteredItems) != 1 || m.FilteredItems[0].title != "Alpha Team (alpha)" {
		t.Errorf("filtered projects = %#v, want matching project", m.FilteredItems)
	}

	m.FilterInput.SetValue("")
	m.ListCursor = 10
	m = m.applyFilter()
	got := make([]string, 0, len(m.FilteredItems))
	for _, item := range m.FilteredItems {
		got = append(got, item.title)
	}
	if strings.Join(got, ",") != "Alpha Team (alpha),Other (other),Zebra (z-project)" {
		t.Errorf("sorted projects = %v", got)
	}
	if m.ListCursor != 0 {
		t.Errorf("ListCursor after filtering = %d, want 0", m.ListCursor)
	}

	m.Step = stepConfig
	m.Workstations = []gcloud.Workstation{
		{Name: "beta-workstation"},
		{Name: "alpha-workstation"},
	}
	m.FilterInput.SetValue("BETA")
	m = m.applyFilter()
	if len(m.FilteredItems) != 1 || m.FilteredItems[0].title != "beta-workstation" {
		t.Errorf("filtered workstations = %#v, want beta workstation", m.FilteredItems)
	}
}

func TestUpdateListNavigationAndSelection(t *testing.T) {
	m := newTestModel(t)
	m.Step = stepProject
	m.Projects = []gcloud.Project{{ID: "a"}, {ID: "b"}}
	m = m.applyFilter()

	model, _ := m.updateList(tea.KeyPressMsg{Code: tea.KeyDown})
	m = asSetupModel(t, model)
	if m.ListCursor != 1 {
		t.Fatalf("cursor after down = %d, want 1", m.ListCursor)
	}
	model, _ = m.updateList(tea.KeyPressMsg{Code: tea.KeyUp})
	m = asSetupModel(t, model)
	if m.ListCursor != 0 {
		t.Fatalf("cursor after up = %d, want 0", m.ListCursor)
	}
	model, cmd := m.updateList(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = asSetupModel(t, model)
	if m.Step != stepConfig || m.Inputs[GcloudProject].Value() != "a" || cmd == nil {
		t.Errorf("project selection = (step %d, project %q, command %v)", m.Step, m.Inputs[GcloudProject].Value(), cmd)
	}

	m.Step = stepConfig
	m.Workstations = []gcloud.Workstation{{
		Project: "project-id", Region: "us-central1", Cluster: "cluster", Config: "config", Name: "picked",
	}}
	m = m.applyFilter()
	model, _ = m.updateList(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = asSetupModel(t, model)
	if m.Step != stepForm || m.Inputs[GcloudName].Value() != "picked" {
		t.Errorf("workstation selection = (step %d, name %q)", m.Step, m.Inputs[GcloudName].Value())
	}

	m.Step = stepProject
	model, cmd = m.updateList(tea.KeyPressMsg{Code: tea.KeyEsc})
	m = asSetupModel(t, model)
	if !m.Aborted || cmd == nil {
		t.Errorf("escape result = (aborted %v, command %v), want abort and quit", m.Aborted, cmd)
	}
}

func TestSelectionHelpers(t *testing.T) {
	m := newTestModel(t)
	m.Inputs[ContextName].SetValue("")
	ws := gcloud.Workstation{
		Project: "p", Region: "r", Cluster: "c", Config: "cfg", Name: "ws",
	}
	m = m.selectWorkstation(ws)
	if m.Step != stepForm || m.Inputs[ContextName].Value() != "ws" ||
		m.Inputs[GcloudProject].Value() != "p" || m.Inputs[GcloudRegion].Value() != "r" ||
		m.Inputs[GcloudCluster].Value() != "c" || m.Inputs[GcloudConfig].Value() != "cfg" ||
		m.Inputs[GcloudName].Value() != "ws" {
		t.Errorf("selectWorkstation() did not populate expected fields: step=%d inputs=%v", m.Step, m.Inputs)
	}

	m.StatusMessage = "previous status"
	m.Inputs[GcloudProject].SetValue("")
	selected, cmd := m.selectProject("new-project")
	if selected.Step != stepConfig || selected.StatusMessage != "Fetching workstations..." ||
		selected.Inputs[GcloudProject].Value() != "new-project" || selected.ListCursor != 0 || cmd == nil {
		t.Errorf("selectProject() = (step %d, status %q, project %q, cursor %d, cmd %v)",
			selected.Step, selected.StatusMessage, selected.Inputs[GcloudProject].Value(), selected.ListCursor, cmd)
	}
}

func TestUpdateMessageHandlers(t *testing.T) {
	t.Run("multiple projects", func(t *testing.T) {
		m := newTestModel(t)
		updated, cmd := m.Update(projectsMsg{{ID: "p2"}, {ID: "p1"}})
		got := asSetupModel(t, updated)
		if got.Step != stepProject || len(got.FilteredItems) != 2 || cmd != nil {
			t.Errorf("projects update = (step %d, items %d, cmd %v)", got.Step, len(got.FilteredItems), cmd)
		}
	})

	t.Run("single project", func(t *testing.T) {
		m := newTestModel(t)
		updated, cmd := m.Update(projectsMsg{{ID: "only-project"}})
		got := asSetupModel(t, updated)
		if got.Step != stepConfig || got.Inputs[GcloudProject].Value() != "only-project" || cmd == nil {
			t.Errorf("single project update = (step %d, project %q, cmd %v)",
				got.Step, got.Inputs[GcloudProject].Value(), cmd)
		}
	})

	t.Run("multiple workstations", func(t *testing.T) {
		m := newTestModel(t)
		updated, cmd := m.Update(workstationsMsg{{Name: "b"}, {Name: "a"}})
		got := asSetupModel(t, updated)
		if got.Step != stepConfig || len(got.FilteredItems) != 2 || cmd != nil {
			t.Errorf("workstations update = (step %d, items %d, cmd %v)", got.Step, len(got.FilteredItems), cmd)
		}
	})

	t.Run("single workstation", func(t *testing.T) {
		m := newTestModel(t)
		updated, cmd := m.Update(workstationsMsg{{Name: "only", Project: "p"}})
		got := asSetupModel(t, updated)
		if got.Step != stepForm || got.Inputs[GcloudName].Value() != "only" || cmd != nil {
			t.Errorf("single workstation update = (step %d, name %q, cmd %v)",
				got.Step, got.Inputs[GcloudName].Value(), cmd)
		}
	})

	t.Run("log and error", func(t *testing.T) {
		m := newTestModel(t)
		updated, cmd := m.Update(logMsg("connected"))
		got := asSetupModel(t, updated)
		if len(got.Logs) != 1 || got.Logs[0] != "connected" || cmd == nil {
			t.Errorf("log update = (logs %v, cmd %v)", got.Logs, cmd)
		}
		updated, cmd = m.Update(errMsg(errors.New("login failed")))
		got = asSetupModel(t, updated)
		if got.StatusMessage != "Error: login failed" || cmd != nil {
			t.Errorf("error update = (status %q, cmd %v)", got.StatusMessage, cmd)
		}
	})

	t.Run("auth URL", func(t *testing.T) {
		m := newTestModel(t)
		updated, cmd := m.Update(authURLMsg("https://example.test/auth"))
		got := asSetupModel(t, updated)
		if got.AuthURL != "https://example.test/auth" || !got.CopiedToClipboard || cmd == nil {
			t.Errorf("auth URL update = (URL %q, copied %v, cmd %v)", got.AuthURL, got.CopiedToClipboard, cmd)
		}
	})
}

func TestValidateAndSubmit(t *testing.T) {
	tests := []struct {
		name       string
		prepare    func(*testing.T, *Model)
		wantStatus string
		wantCmd    bool
	}{
		{
			name:       "invalid port",
			prepare:    func(_ *testing.T, m *Model) { m.Inputs[Port].SetValue("not-a-port") },
			wantStatus: "Error: Port must be a number",
		},
		{
			name:       "port out of range",
			prepare:    func(_ *testing.T, m *Model) { m.Inputs[Port].SetValue("65536") },
			wantStatus: "Error: Port must be a number",
		},
		{name: "duplicate port", prepare: func(_ *testing.T, m *Model) {
			m.Config.Contexts["other"] = &types.Context{Port: 22022}
		}, wantStatus: `Error: Port 22022 is already used by context "other".`},
		{
			name:       "missing required field",
			prepare:    func(_ *testing.T, m *Model) { m.Inputs[GcloudRegion].SetValue("") },
			wantStatus: "Error: gcloud: Region is a required field.",
		},
		{name: "known hosts missing", prepare: func(t *testing.T, m *Model) {
			t.Helper()
			m.Inputs[KnownHostsFile].SetValue(filepath.Join(t.TempDir(), "missing"))
		}, wantStatus: "Error: known hosts file does not exist:"},
		{name: "known hosts directory", prepare: func(t *testing.T, m *Model) {
			t.Helper()
			m.Inputs[KnownHostsFile].SetValue(t.TempDir())
		}, wantStatus: "Error: known hosts must not be directory:"},
		{name: "valid form", prepare: func(t *testing.T, m *Model) {
			t.Helper()
			knownHosts := filepath.Join(t.TempDir(), "known_hosts")
			if err := os.WriteFile(knownHosts, nil, 0o600); err != nil {
				t.Fatal(err)
			}
			m.Inputs[KnownHostsFile].SetValue(knownHosts)
		}, wantCmd: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := newTestModel(t)
			if tt.prepare != nil {
				tt.prepare(t, &m)
			}
			updated, cmd := m.validateAndSubmit()
			got := asSetupModel(t, updated)
			if tt.wantStatus != "" && !strings.Contains(got.StatusMessage, tt.wantStatus) {
				t.Errorf("StatusMessage = %q, want substring %q", got.StatusMessage, tt.wantStatus)
			}
			if (cmd != nil) != tt.wantCmd {
				t.Errorf("command is nil = %v, want %v", cmd == nil, !tt.wantCmd)
			}
		})
	}
}

func TestFormNavigationAndWindowSize(t *testing.T) {
	m := newTestModel(t)
	m.Step = stepForm
	m.Focused = ContextName
	updated, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	m = asSetupModel(t, updated)
	if m.Focused != Port || cmd != nil {
		t.Errorf("tab navigation = (focused %d, cmd %v), want Port and nil", m.Focused, cmd)
	}
	m.Focused = ContextName
	updated, cmd = m.Update(tea.KeyPressMsg{Code: tea.KeyUp})
	m = asSetupModel(t, updated)
	if m.Focused != Submit || cmd != nil {
		t.Errorf("up navigation = (focused %d, cmd %v), want Submit and nil", m.Focused, cmd)
	}
	_, cmd = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if cmd == nil {
		t.Fatal("enter on Submit returned nil command")
	}
	updated, cmd = m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m = asSetupModel(t, updated)
	if m.Width != 120 || m.Height != 40 || cmd != nil {
		t.Errorf("window size = (%d, %d, %v), want (120, 40, nil)", m.Width, m.Height, cmd)
	}
}

func TestLoginStepKeysAndWaiters(t *testing.T) {
	m := newTestModel(t)
	updated, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	got := asSetupModel(t, updated)
	if !got.Aborted || cmd == nil {
		t.Errorf("escape result = (aborted %v, cmd %v)", got.Aborted, cmd)
	}

	m = newTestModel(t)
	updated, cmd = m.Update(tea.KeyPressMsg{Code: 'y', Mod: tea.ModCtrl})
	got = asSetupModel(t, updated)
	if got.CopiedToClipboard || cmd != nil {
		t.Errorf("Ctrl+Y without URL = (copied %v, cmd %v)", got.CopiedToClipboard, cmd)
	}
	m.AuthURL = "https://example.test/auth"
	updated, cmd = m.Update(tea.KeyPressMsg{Code: 'y', Mod: tea.ModCtrl})
	got = asSetupModel(t, updated)
	if !got.CopiedToClipboard || cmd == nil {
		t.Errorf("Ctrl+Y with URL = (copied %v, cmd %v)", got.CopiedToClipboard, cmd)
	}

	m = newTestModel(t)
	m.LogChan <- "log message"
	if msg := m.waitForLog()(); msg != logMsg("log message") {
		t.Errorf("waitForLog() message = %#v", msg)
	}
	close(m.LogChan)
	if msg := m.waitForLog()(); msg != nil {
		t.Errorf("waitForLog(closed) message = %#v, want nil", msg)
	}
	if msg := (Model{}).waitForAuthURL()(); msg != nil {
		t.Errorf("waitForAuthURL(nil config) = %#v, want nil", msg)
	}
	m.Config.AuthURLChan = make(chan string, 1)
	m.Config.AuthURLChan <- "https://example.test/auth"
	if msg := m.waitForAuthURL()(); msg != authURLMsg("https://example.test/auth") {
		t.Errorf("waitForAuthURL() message = %#v", msg)
	}
	close(m.Config.AuthURLChan)
	if msg := m.waitForAuthURL()(); msg != nil {
		t.Errorf("waitForAuthURL(closed) = %#v, want nil", msg)
	}
}
