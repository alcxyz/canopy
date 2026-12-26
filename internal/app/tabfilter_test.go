package app

import (
	"testing"

	"github.com/alcxyz/canopy/internal/model"
)

func TestTabsKeepTheirOwnFilters(t *testing.T) {
	m := newTestModel()
	m.myTasks = []model.Task{{ID: "1", Title: "one", Type: model.TypeBug}, {ID: "2", Title: "two", Type: model.TypeTask}}
	m.teamTasks = []model.Task{{ID: "3", Title: "one", Assignee: "ann"}, {ID: "4", Title: "two", Assignee: "bob"}}

	m, _ = press(t, m, "s", "/", "o", "n", "e", "enter", "F") // type:bug, /one, dates: created
	m, _ = press(t, m, "3")
	if m.hasFilters() || m.dateField() != "updated" || len(m.currentTasks()) != 2 {
		t.Fatalf("Team should start unfiltered, got %q dates %s", m.filterIndicator(), m.dateField())
	}
	m, _ = press(t, m, "d", "d") // assignee:bob

	m, _ = press(t, m, "h", "h")
	if got := m.filterIndicator(); got != "[/one type:bug]" || m.dateField() != "created" {
		t.Errorf("My Tasks filters = %q dates %s", got, m.dateField())
	}
	if got := m.currentTasks(); len(got) != 1 || got[0].ID != "1" {
		t.Errorf("My Tasks shows %+v", got)
	}

	m, _ = press(t, m, "esc", "l", "l")
	if got := m.filterIndicator(); got != "[assignee:bob]" {
		t.Errorf("clearing My Tasks changed Team's filters to %q", got)
	}
	m, _ = press(t, m, "1")
	if m.hasFilters() {
		t.Errorf("cleared filters came back: %q", m.filterIndicator())
	}
}

func TestTabsKeepTheirOwnHistoryWindow(t *testing.T) {
	m := newTestModel(&fakeBackend{name: "A"})
	m.teamTasks = []model.Task{{ID: "3", Assignee: "ann"}}
	m, _ = press(t, m, "3", "d", "1") // Team filters the default window by assignee
	for range 8 {                     // My Tasks: "last quarter"
		m, _ = press(t, m, "f")
	}
	wide := m.scopeDays

	m, cmd := press(t, m, "3")
	if m.scopeDays != defaultScopeDays || cmd == nil {
		t.Errorf("Team should reload its own window, scope = %d", m.scopeDays)
	}
	m, cmd = press(t, m, "1")
	if m.scopeDays != wide || cmd == nil {
		t.Errorf("My Tasks should reload its wider window, scope = %d, want %d", m.scopeDays, wide)
	}
	if v, _ := m.activeCycleValue("date"); v != "last quarter" {
		t.Errorf("date filter = %q", v)
	}
}

func TestLeavingViewDiscardsItsFilters(t *testing.T) {
	m := newTestModel(&fakeBackend{name: "A"})
	m, _ = press(t, m, "/", "x", "enter", "5", "enter")
	if !m.viewOpen() || m.hasFilters() {
		t.Fatalf("view should open unfiltered, open=%v filters=%q", m.viewOpen(), m.filterIndicator())
	}
	m, _ = press(t, m, "F", "/", "y", "enter", "1")
	if got := m.filterIndicator(); got != "[/x]" {
		t.Errorf("My Tasks filters = %q, want [/x]", got)
	}
	m, _ = press(t, m, "5", "enter")
	if m.hasFilters() || m.dateField() != "updated" {
		t.Errorf("reopened view kept filters %q dates %s", m.filterIndicator(), m.dateField())
	}
	m, _ = press(t, m, "F", "esc", "enter")
	if m.dateField() != "updated" {
		t.Errorf("view opened after esc uses dates %s", m.dateField())
	}
}
