package app

import (
	"context"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/alcxyz/canopy/internal/backend"
	"github.com/alcxyz/canopy/internal/config"
	"github.com/alcxyz/canopy/internal/model"
)

// recordingBackend records the titles of the items created in it.
type recordingBackend struct {
	fakeBackend
	created []string
}

func (r *recordingBackend) CreateTask(_ context.Context, p backend.CreateTaskParams) (backend.CreateTaskResult, error) {
	r.created = append(r.created, p.Title)
	return backend.CreateTaskResult{}, nil
}

func destinationModel(backends ...backend.Backend) Model {
	m := newTestModel(backends...)
	m.cfg.Profiles = []config.Profile{
		{Name: "A", Org: "acme", Project: "web", Team: []string{"ann"}},
		{Name: "B", Org: "other", Project: "api", Team: []string{"bob"}},
	}
	return m
}

func submit(m Model) (Model, tea.Cmd) {
	next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyCtrlS})
	return next.(Model), cmd
}

func TestCreateRequiresChoosingAmongProfiles(t *testing.T) {
	a := &recordingBackend{fakeBackend: fakeBackend{name: "A"}}
	b := &recordingBackend{fakeBackend: fakeBackend{name: "B"}}
	m := destinationModel(a, b)
	m, _ = press(t, m, "c")
	m.form.values[formFieldTitle] = "secret"

	m, cmd := submit(m)
	if cmd != nil || m.form.submitting || !strings.Contains(m.form.err, "profile") {
		t.Fatalf("submitted without a chosen profile, err = %q", m.form.err)
	}
	if !strings.Contains(m.View(), "choose one") {
		t.Error("form should ask for a profile")
	}

	m, _ = press(t, m, "l", "l")
	if !strings.Contains(m.View(), "B (other/api)") {
		t.Error("form should show the chosen profile with its organization")
	}
	_, cmd = submit(m)
	if cmd == nil {
		t.Fatal("nothing submitted")
	}
	cmd()
	if len(a.created) != 0 || len(b.created) != 1 {
		t.Errorf("created in A: %v, in B: %v, want only B", a.created, b.created)
	}
}

func TestCreateWithOneDestinationStartsAtTitle(t *testing.T) {
	m := destinationModel(&fakeBackend{name: "A"}, &fakeBackend{name: "B"})
	m.navStack = []model.Task{{ID: "7", Profile: "B"}}
	m.openCreateForm()
	if m.form.field != formFieldTitle || !strings.Contains(m.View(), "B (other/api)") {
		t.Error("a child's form should show the parent's profile and start at the title")
	}

	m = destinationModel(&fakeBackend{name: "A"})
	m.openCreateForm()
	if m.form.field != formFieldTitle || m.form.destIdx != 0 || !strings.Contains(m.View(), "A (acme/web)") {
		t.Error("the only profile should be selected and shown")
	}
	m.form.values[formFieldAssignee] = "typed"
	m.form.field = formFieldProfile
	m, _ = press(t, m, "l", "h")
	if got := m.form.values[formFieldAssignee]; got != "typed" {
		t.Errorf("assignee = %q after cycling a single profile", got)
	}
}

func TestChangingDestinationResetsItsDefaults(t *testing.T) {
	m := destinationModel(&fakeBackend{name: "A"}, &fakeBackend{name: "B"})
	m.openCreateForm()
	m, _ = press(t, m, "l")
	seqA := m.formSeq
	m = send(m, iterationResolvedMsg{formSeq: seqA, path: `web\Sprint 1`})
	if m.form.values[formFieldAssignee] != "ann" || m.form.values[formFieldIteration] != `web\Sprint 1` {
		t.Fatalf("defaults for A = %q", m.form.values)
	}

	m, _ = press(t, m, "l")
	m = send(m, iterationResolvedMsg{formSeq: seqA, path: `web\Sprint 1`})
	if m.form.values[formFieldAssignee] != "bob" || m.form.values[formFieldIteration] != "" {
		t.Errorf("values from A kept for B: %q", m.form.values)
	}
	m = send(m, iterationResolvedMsg{formSeq: m.formSeq, path: `api\Sprint 9`})
	if got := m.form.values[formFieldIteration]; got != `api\Sprint 9` {
		t.Errorf("sprint = %q", got)
	}
}

func TestEndingSearchRestoresHistoryWindow(t *testing.T) {
	for name, keys := range map[string][]string{
		"escape":  {"/", "esc"},
		"emptied": {"/", "backspace", "enter"},
	} {
		t.Run(name, func(t *testing.T) {
			m := newTestModel(&fakeBackend{name: "A"})
			m.filterQuery = "x"
			m.scopeDays, m.filterDays = 180, 180
			m, cmd := press(t, m, keys...)
			if m.scopeDays != defaultScopeDays || cmd == nil {
				t.Errorf("scope = %d days after the last filter was removed", m.scopeDays)
			}
		})
	}
}

func TestCreateFormFitsSmallTerminal(t *testing.T) {
	m := destinationModel(&fakeBackend{name: "A"}, &fakeBackend{name: "B"})
	m.cfg.Profiles[0].Project = strings.Repeat("p", 80)
	m.width, m.height = 80, 24
	m.openCreateForm()
	m, _ = press(t, m, "l")
	for i := range m.form.values {
		m.form.values[i] = strings.Repeat("x", 100)
	}
	m.form.err = strings.Repeat("long error ", 30)
	for field := range formFieldCount {
		m.form.field = field
		view := m.View()
		if n := strings.Count(view, "\n") + 1; n > m.height {
			t.Errorf("field %d: form has %d lines for height %d", field, n, m.height)
		}
		if !strings.Contains(view, "A (acme/") || !strings.Contains(view, "long error") {
			t.Errorf("field %d: profile or error is missing", field)
		}
	}
}
