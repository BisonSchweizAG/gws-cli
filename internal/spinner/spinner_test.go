package spinner

import (
	"testing"

	bubblespinner "charm.land/bubbles/v2/spinner"
	tea "charm.land/bubbletea/v2"
)

func TestModelInitUpdateAndView(t *testing.T) {
	m := model{spinner: bubblespinner.New(), title: " working"}
	if m.Init() == nil {
		t.Fatal("Init() returned a nil command")
	}

	updated, cmd := m.Update(struct{}{})
	if cmd != nil {
		t.Fatalf("Update(other) command = %v, want nil", cmd)
	}
	if got := updated.(model).View().Content; got == "" {
		t.Fatal("View() returned empty content before quitting")
	}

	updated, cmd = m.Update(bubblespinner.TickMsg{})
	if _, ok := updated.(model); !ok {
		t.Fatalf("Update(TickMsg) returned %T, want model", updated)
	}
	if cmd == nil {
		t.Fatal("Update(TickMsg) returned a nil command")
	}

	updated, cmd = m.Update(tea.QuitMsg{})
	if cmd != nil {
		t.Fatalf("Update(QuitMsg) command = %v, want nil", cmd)
	}
	quitting, ok := updated.(model)
	if !ok || !quitting.quitting {
		t.Fatalf("Update(QuitMsg) model = %#v, want quitting model", updated)
	}
	if got := quitting.View().Content; got != "" {
		t.Errorf("View() while quitting = %q, want empty", got)
	}
}

func TestStartWhenDisabledAndStopWithoutProgram(t *testing.T) {
	previous := disabled
	disabled = true
	t.Cleanup(func() { disabled = previous })

	s := Start("disabled spinner")
	if s.p != nil {
		t.Fatal("Start() created a program while disabled")
	}
	s.Stop()

	(&Spinner{}).Stop()
}
