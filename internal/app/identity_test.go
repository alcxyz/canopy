package app

import (
	"testing"

	"github.com/alcxyz/canopy/internal/config"
	"github.com/alcxyz/canopy/internal/model"
)

// twoOrgModel has profiles A and C in one Azure organization and B in another.
func twoOrgModel() Model {
	m := newTestModel()
	m.cfg.Profiles = []config.Profile{
		{Name: "A", Backend: config.BackendAzureBoards, Org: "acme", Project: "web"},
		{Name: "B", Backend: config.BackendAzureBoards, Org: "other", Project: "web"},
		{Name: "C", Backend: config.BackendAzureBoards, Org: "Acme", Project: "api"},
	}
	return m
}

func titles(tasks []model.Task) []string {
	out := make([]string, len(tasks))
	for i, t := range tasks {
		out[i] = t.Title
	}
	return out
}

func TestChildTasksIgnoreSameIDInOtherOrganization(t *testing.T) {
	m := twoOrgModel()
	m.teamTasks = []model.Task{
		{ID: "1", Title: "A parent", Profile: "A"},
		{ID: "1", Title: "B parent", Profile: "B"},
		{ID: "2", ParentID: "1", Title: "A child", Profile: "A"},
		{ID: "2", ParentID: "1", Title: "B child", Profile: "B"},
	}
	for i, want := range []string{"A child", "B child"} {
		m.navStack = m.teamTasks[i : i+1 : i+1]
		if got := titles(m.levelTasks(1)); len(got) != 1 || got[0] != want {
			t.Errorf("children of %q = %v, want [%s]", m.teamTasks[i].Title, got, want)
		}
	}
}

func TestChildTasksSpanProjectsInOneOrganization(t *testing.T) {
	m := twoOrgModel()
	m.myTasks = []model.Task{{ID: "2", ParentID: "1", Title: "child", Profile: "C"}}
	m.teamTasks = []model.Task{{ID: "2", ParentID: "1", Title: "same child", Profile: "A"}}
	if got := titles(m.childTasks(model.Task{ID: "1", Profile: "A"})); len(got) != 1 || got[0] != "child" {
		t.Errorf("children = %v, want the shared child once", got)
	}
}

func TestSiblingNavigationSeparatesOrganizations(t *testing.T) {
	m := twoOrgModel()
	m.activeTab = tabTeam
	m.teamTasks = []model.Task{
		{ID: "1", Title: "A one", Profile: "A"},
		{ID: "5", Title: "A five", Profile: "A"},
		{ID: "1", Title: "B one", Profile: "B"},
		{ID: "6", Title: "B six", Profile: "B"},
	}
	m, _ = press(t, m, "j", "j", "enter")
	if got := m.navStack[0].Title; got != "B one" {
		t.Fatalf("entered %q", got)
	}
	m, _ = press(t, m, "]")
	if got := m.navStack[0].Title; got != "B six" {
		t.Errorf("next sibling = %q, want B six", got)
	}
	m, _ = press(t, m, "[", "[")
	if got := m.navStack[0].Title; got != "A five" {
		t.Errorf("previous sibling = %q, want A five", got)
	}
}

func TestSiblingNavigationWithSharedTasks(t *testing.T) {
	m := twoOrgModel()
	m.activeTab = tabTeam
	// A and C both loaded task 1; B's task 1 is unrelated.
	m.teamTasks = []model.Task{
		{ID: "1", Title: "B one", Profile: "B"},
		{ID: "1", Title: "A one", Profile: "A"},
		{ID: "1", Title: "C one", Profile: "C"},
		{ID: "2", Title: "C two", Profile: "C"},
	}
	m, _ = press(t, m, "G", "k", "enter", "]")
	if got := m.navStack[0].Title; got != "C two" {
		t.Errorf("next sibling of C's copy = %q, want C two", got)
	}

	// After a refresh only A's copy is left.
	m.navStack = []model.Task{{ID: "1", Title: "C one", Profile: "C"}}
	m.teamTasks = append(m.teamTasks[:2:2], m.teamTasks[3])
	m, _ = press(t, m, "]")
	if got := m.navStack[0].Title; got != "C two" {
		t.Errorf("next sibling after losing C's copy = %q, want C two", got)
	}
}
