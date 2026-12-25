package app

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func TestCreateFormSurvivesNarrowTerminals(t *testing.T) {
	m := newTestModel(&fakeBackend{name: "A"})
	m.openCreateForm()
	m, _ = press(t, m, "a", "b", "ø", "c")

	for width := range 100 {
		m = send(m, tea.WindowSizeMsg{Width: width, Height: 40})
		if m.View() == "" {
			t.Fatalf("form rendered nothing at width %d", width)
		}
	}
	if got := m.form.values[formFieldTitle]; got != "abøc" {
		t.Errorf("title after resizing = %q", got)
	}
	if !strings.Contains(m.View(), "abøc") {
		t.Error("title should be shown in full once there is room")
	}
}

func TestTextInputKeepsLastCharacterWhenNoWidthIsLeft(t *testing.T) {
	var f createForm
	f.values[formFieldTitle] = "abc"
	for _, width := range []int{-20, 0, 1} {
		if got := f.textInput(formFieldTitle, width); got != "c" {
			t.Errorf("textInput(width %d) = %q, want %q", width, got, "c")
		}
	}
}
