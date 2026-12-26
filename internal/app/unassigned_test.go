package app

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/alcxyz/canopy/internal/cache"
	"github.com/alcxyz/canopy/internal/config"
	"github.com/alcxyz/canopy/internal/model"
)

// assigneeBackend answers each query with one task named after its assignee
// filter.
type assigneeBackend struct{ fakeBackend }

func (b *assigneeBackend) ListTasks(ctx context.Context, f config.Filter) ([]model.Task, error) {
	if _, err := b.fakeBackend.ListTasks(ctx, f); err != nil {
		return nil, err
	}
	return []model.Task{{ID: "for:" + f.Assignee, Profile: b.name}}, nil
}

func TestUnassignedTabListsUnassignedWork(t *testing.T) {
	filters := make(chan config.Filter, 10)
	m := newTestModel(&assigneeBackend{fakeBackend{name: "A", filters: filters}})
	m = send(m, m.startLoad()())
	close(filters)

	var team, unassigned config.Filter
	for f := range filters {
		switch {
		case f.Assignee == config.AssigneeNone:
			unassigned = f
		case f.Assignee == "" && reflect.DeepEqual(f.Status, activeTaskStates):
			team = f
		}
	}
	team.Assignee = config.AssigneeNone
	if !reflect.DeepEqual(unassigned, team) {
		t.Errorf("unassigned query = %+v, want Team's scope %+v", unassigned, team)
	}

	m, _ = press(t, m, "2")
	if got := m.currentTasks(); len(got) != 1 || got[0].ID != "for:unassigned" {
		t.Errorf("Unassigned shows %+v", got)
	}
	m, _ = press(t, m, "3")
	if got := m.currentTasks(); len(got) != 1 || got[0].ID != "for:" {
		t.Errorf("Team shows %+v", got)
	}
	if want := "1 my · 1 unassigned · 1 team · 1 done"; m.statusMsg != want {
		t.Errorf("status = %q, want %q", m.statusMsg, want)
	}
}

func TestUnassignedTasksSurviveAFailedProfile(t *testing.T) {
	m := newTestModel(&fakeBackend{name: "A"}, &fakeBackend{name: "B"})
	m.unassignedTasks = append(tasks("A", 1), tasks("B", 1)...)
	m = send(m, tasksLoadedMsg{seq: m.loadSeq, unassignedTasks: tasks("A", 2), failures: []profileFailure{{"B", errors.New("timeout")}}})
	if len(m.unassignedTasks) != 3 { // 2 fresh from A + 1 kept from B
		t.Errorf("unassigned tasks = %d, want 3", len(m.unassignedTasks))
	}
}

func TestDrillDownIncludesUnassignedChildren(t *testing.T) {
	m := newTestModel()
	m.myTasks = []model.Task{{ID: "1", Title: "parent"}}
	m.unassignedTasks = []model.Task{{ID: "2", ParentID: "1", Title: "child"}}
	m, _ = press(t, m, "enter")
	if got := m.currentTasks(); len(got) != 1 || got[0].ID != "2" {
		t.Errorf("subtasks = %+v, want the unassigned child", got)
	}
}

func TestUnassignedTasksAreCached(t *testing.T) {
	dir := t.TempDir()
	cs, err := cache.New(dir, config.Config{}.CacheKey())
	if err != nil {
		t.Fatal(err)
	}
	m := newTestModel()
	m.cache, m.cacheWrites, m.loadSeq = cs, &cacheWriter{}, 1
	m.unassignedTasks = tasks("A", 2)
	m.saveCachedTasks()

	deadline := time.Now().Add(2 * time.Second)
	for {
		restored := New(Options{CacheDir: dir})
		if len(restored.unassignedTasks) == 2 && restored.tasksStatus != "" {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("restored %d unassigned tasks, status %q", len(restored.unassignedTasks), restored.tasksStatus)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestSavedTabReopens(t *testing.T) {
	type numbered struct { // the state written up to 0.3.0
		ActiveTab int `json:"active_tab"`
	}
	tests := []struct {
		name  string
		state any
		want  tab
	}{
		{"0.3.0 My Tasks", numbered{0}, tabMyTasks},
		{"0.3.0 Team", numbered{1}, tabTeam},
		{"0.3.0 Done", numbered{2}, tabDone},
		{"0.3.0 Views", numbered{3}, tabViews},
		{"number out of range", numbered{4}, tabMyTasks},
		{"negative number", numbered{-1}, tabMyTasks},
		{"unknown key", cache.UIState{Tab: "gone"}, tabMyTasks},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			cs, err := cache.New(dir, config.Config{}.CacheKey())
			if err != nil {
				t.Fatal(err)
			}
			if err := cs.Set("state", tt.state); err != nil {
				t.Fatal(err)
			}
			if got := New(Options{CacheDir: dir}).activeTab; got != tt.want {
				t.Errorf("opened %s, want %s", tabNames[got], tabNames[tt.want])
			}
		})
	}

	for i, name := range tabNames {
		dir := t.TempDir()
		m := New(Options{CacheDir: dir})
		m, _ = press(t, m, name[:1])
		if got := New(Options{CacheDir: dir}).activeTab; m.activeTab != tab(i) || got != tab(i) {
			t.Errorf("key %s opened %s and restored %s, want %s", name[:1], tabNames[m.activeTab], tabNames[got], name)
		}
	}
}

func TestFilterIndicatorStaysOnScreen(t *testing.T) {
	for _, width := range []int{30, 60, 80, 90, 160} {
		m := newTestModel()
		m.width, m.height = width, 24
		m.unassignedTasks = tasks("A", 50)
		m, _ = press(t, m, "2")
		if tabs := strings.Split(m.renderHeader(), "\n")[2]; width == 80 && !strings.Contains(tabs, tabNames[tabViews]) {
			t.Errorf("tabs wrap in 80 columns: %q", tabs)
		}

		m, _ = press(t, m, "/", "T", "a", "s", "k", "enter")
		shown := false
		for _, line := range strings.Split(m.renderHeader(), "\n") {
			shown = shown || strings.Contains(ansi.Truncate(line, width, ""), "[/Task]")
		}
		if !shown {
			t.Errorf("filter is not visible at width %d:\n%s", width, m.renderHeader())
		}
		if lines := strings.Count(m.View(), "\n") + 1; lines > m.height {
			t.Errorf("width %d renders %d lines for height %d", width, lines, m.height)
		}
	}
}

func TestLoadProblemsPrecedeCounts(t *testing.T) {
	m := newTestModel(&fakeBackend{name: "A"}, &fakeBackend{name: "B"})
	m = send(m, tasksLoadedMsg{seq: m.loadSeq, truncated: true, failures: []profileFailure{{"B", errors.New("timeout")}}})
	want := "some results capped (newest kept) · failed B: timeout · 0 my · 0 unassigned · 0 team · 0 done"
	if m.statusMsg != want {
		t.Errorf("status = %q, want %q", m.statusMsg, want)
	}
}
