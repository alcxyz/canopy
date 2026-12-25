package app

import (
	"context"
	"fmt"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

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
	if m.form.values[formFieldAssignee] != "" || m.form.values[formFieldIteration] != `web\Sprint 1` {
		t.Fatalf("defaults for A = %q", m.form.values)
	}
	m.form.values[formFieldAssignee] = "ann"

	m, _ = press(t, m, "l")
	m = send(m, iterationResolvedMsg{formSeq: seqA, path: `web\Sprint 1`})
	if m.form.values[formFieldAssignee] != "" || m.form.values[formFieldIteration] != "" {
		t.Errorf("values from A kept for B: %q", m.form.values)
	}
	m = send(m, iterationResolvedMsg{formSeq: m.formSeq, path: `api\Sprint 9`})
	if got := m.form.values[formFieldIteration]; got != `api\Sprint 9` {
		t.Errorf("sprint = %q", got)
	}
}

func TestCreatedItemStaysInStatusUntilNextLoad(t *testing.T) {
	m := newTestModel(&fakeBackend{name: "A"})
	m.statusMsg = "copied URL to clipboard"
	m.openCreateForm()
	m = send(m, taskCreatedMsg{task: model.Task{ID: "42", Type: model.TypeTask, Title: "new"}})
	if status := m.renderStatusBar(); !strings.HasSuffix(status, "Created task #42") {
		t.Errorf("status during the refresh = %q", status)
	}
	m = send(m, tasksLoadedMsg{seq: m.loadSeq, days: m.scopeDays})
	if status := m.renderStatusBar(); !strings.Contains(status, "Created task #42 · ") || !strings.Contains(status, "0 team") {
		t.Errorf("status after the refresh = %q", status)
	}
	m, _ = press(t, m, "r")
	if status := m.renderStatusBar(); strings.Contains(status, "#42") {
		t.Errorf("status after the next load = %q", status)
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

// TestCreateFormFitsEveryTerminal checks that whatever can be edited or
// submitted is on screen, for every size, focused field and message.
func TestCreateFormFitsEveryTerminal(t *testing.T) {
	long := strings.Repeat("Consulting-", 8)
	m := newTestModel(&fakeBackend{name: long + "East"}, &fakeBackend{name: long + "West"})
	m.cfg.Profiles = []config.Profile{
		{Name: long + "East", Org: "acme", Project: "web"},
		{Name: long + "West", Org: "other", Project: "web"},
	}
	m.openCreateForm()
	m, _ = press(t, m, "l", "l")
	for i := range m.form.values {
		m.form.values[i] = strings.Repeat("界x\t", 50)
	}
	m.form.values[formFieldStartDate], m.form.values[formFieldTargetDate] = "", ""

	// Widths around the limits: the narrowest form (39) and the widest (76).
	for _, width := range []int{1, 20, 38, 39, 40, 49, 75, 76, 80, 90} {
		t.Run(fmt.Sprintf("width %d", width), func(t *testing.T) {
			t.Parallel()
			open := 0
			for height := 1; height <= 40; height++ {
				for field := range formFieldCount {
					for _, message := range []string{"", "short error", strings.Repeat("long error ", 40)} {
						m := m
						m.width, m.height = width, height
						m.form.field, m.form.err = field, message
						if m.formFits() {
							open++
						}
						checkFormOnScreen(t, m, long+"West(other/web)")
					}
				}
			}
			if wide := width >= 39; wide != (open > 0) {
				t.Errorf("form was usable %d times", open)
			}
		})
	}
}

// checkFormOnScreen fails unless the form shows the destination, the focused
// field and any error, or else accepts no input.
func checkFormOnScreen(t *testing.T, m Model, destination string) {
	t.Helper()
	view := ansi.Strip(m.View())
	lines := strings.Split(view, "\n")
	if len(lines) > m.height {
		t.Fatalf("height %d: view has %d lines", m.height, len(lines))
	}

	sent, cmd := submit(m)
	if !m.formFits() {
		typed, _ := press(t, m, "z")
		if typed.form.values != m.form.values || cmd != nil || sent.form.submitting {
			t.Fatalf("height %d: form accepts input it cannot show", m.height)
		}
		return
	}
	if cmd == nil || !sent.form.submitting {
		t.Fatalf("height %d: submit refused: %q", m.height, sent.form.err)
	}
	field := m.form.field
	// Wrapped text can only be searched without borders and spacing.
	flat := strings.NewReplacer("│", "", " ", "").Replace(strings.Join(lines, ""))
	switch {
	case !strings.Contains(flat, destination):
		t.Fatalf("height %d: destination not shown in full:\n%s", m.height, view)
	case !strings.Contains(view, "  "+formFieldSpecs[field].label+" "):
		t.Fatalf("height %d: focused field %d not shown:\n%s", m.height, field, view)
	case field != formFieldType && field != formFieldProfile && !strings.Contains(view, "█"):
		t.Fatalf("height %d: cursor of field %d not shown:\n%s", m.height, field, view)
	case m.form.err != "" && !strings.Contains(view, m.form.err[:10]):
		t.Fatalf("height %d: error not shown:\n%s", m.height, view)
	}
}

func TestCreateFormShowsEverythingAt80x24(t *testing.T) {
	m := destinationModel(&fakeBackend{name: "A"}, &fakeBackend{name: "B"})
	m.width, m.height = 80, 24
	m.openCreateForm()
	m, _ = press(t, m, "l")
	view := m.View()
	for _, want := range []string{"Create work item", "Title", "Criteria", "Parent", "A (acme/web)", "ctrl+s submit"} {
		if !strings.Contains(view, want) {
			t.Errorf("%q is missing at 80x24", want)
		}
	}
}

func TestPausedFormCanBeCancelled(t *testing.T) {
	m := destinationModel(&fakeBackend{name: "A"})
	m.openCreateForm()
	m.width, m.height = 20, 5
	m, _ = press(t, m, "esc")
	if m.showForm {
		t.Error("esc should close a form that does not fit")
	}
}
