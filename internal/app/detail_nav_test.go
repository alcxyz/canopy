package app

import (
	"testing"

	"github.com/alcxyz/canopy/internal/model"
)

func TestDetailNavigationAfterRefresh(t *testing.T) {
	task := func(id, profile string) model.Task {
		return model.Task{ID: id, Title: profile + id, Profile: profile}
	}
	before := []model.Task{task("1", "A"), task("2", "A"), task("3", "A"), task("4", "A")}
	tests := []struct {
		name  string
		shown int
		after []model.Task
		key   string
		want  string
	}{
		{"unchanged, next", 1, before, "]", "A3"},
		{"unchanged, previous", 1, before, "[", "A1"},
		{"earlier row removed, next", 1, before[1:], "]", "A3"},
		{"earlier row removed, no previous", 1, before[1:], "[", "A2"},
		{"row added above, next", 1, append([]model.Task{task("9", "A")}, before...), "]", "A3"},
		{"row added above, previous", 1, append([]model.Task{task("9", "A")}, before...), "[", "A1"},
		{"shown task removed, next", 1, []model.Task{before[0], before[2], before[3]}, "]", "A3"},
		{"shown task removed, previous", 1, []model.Task{before[0], before[2], before[3]}, "[", "A1"},
		{"same ID in another organization", 1, []model.Task{task("1", "A"), task("2", "B"), task("2", "A"), task("3", "A")}, "]", "A3"},
		{"last task removed, no next", 3, before[:3], "]", "A4"},
		{"last task removed, previous", 3, before[:3], "[", "A3"},
		{"only one task left, previous", 3, before[:1], "[", "A1"},
		{"list emptied", 1, nil, "]", "A2"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := twoOrgModel()
			m.activeTab = tabTeam
			m.teamTasks = before
			m.cursor = tt.shown
			m, _ = press(t, m, "i")
			if m.detailTask.Title != before[tt.shown].Title {
				t.Fatalf("overlay opened on %q", m.detailTask.Title)
			}

			m.teamTasks = tt.after
			m.clampCursor()
			m, _ = press(t, m, tt.key)
			if m.detailTask.Title != tt.want {
				t.Errorf("detail shows %q, want %q", m.detailTask.Title, tt.want)
			}
			// The cursor follows the shown task, unless a refresh removed it.
			listed := false
			for _, task := range tt.after {
				listed = listed || task.Title == tt.want
			}
			if got, _ := m.taskAtCursor(); listed && got.Title != tt.want {
				t.Errorf("cursor is on %q, want %q", got.Title, tt.want)
			}
		})
	}
}
