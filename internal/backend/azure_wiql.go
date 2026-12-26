package backend

import (
	"fmt"
	"strings"

	"github.com/alcxyz/canopy/internal/config"
	"github.com/alcxyz/canopy/internal/model"
)

// ── State mapping ───────────────────────────────────────────────────────

// canopy → Azure DevOps state names (covers the Agile, Scrum, CMMI and Basic
// process templates). Names absent from a project's process simply match
// nothing.
var stateToAzure = map[model.TaskState][]string{
	model.StateTodo:       {"New", "Proposed", "To Do", "Approved"},
	model.StateInProgress: {"Active", "Committed", "In Progress", "Doing"},
	model.StateInReview:   {"Resolved"},
	model.StateDone:       {"Closed", "Done"},
	model.StateClosed:     {"Closed", "Done", "Removed"},
}

// Azure → canopy (reverse lookup).
var azureToState = map[string]model.TaskState{
	"New":         model.StateTodo,
	"Proposed":    model.StateTodo,
	"To Do":       model.StateTodo,
	"Approved":    model.StateTodo,
	"Active":      model.StateInProgress,
	"Committed":   model.StateInProgress,
	"In Progress": model.StateInProgress,
	"Doing":       model.StateInProgress,
	"Resolved":    model.StateInReview,
	"Closed":      model.StateDone,
	"Done":        model.StateDone,
	"Removed":     model.StateClosed,
}

func mapAzureState(s string) model.TaskState {
	if st, ok := azureToState[s]; ok {
		return st
	}
	return model.TaskState(strings.ToLower(s))
}

// ── Type mapping ────────────────────────────────────────────────────────

var typeToAzure = map[model.TaskType]string{
	model.TypeFeature:   "Feature",
	model.TypeBug:       "Bug",
	model.TypeUserStory: "User Story",
	model.TypeTask:      "Task",
	model.TypeEpic:      "Epic",
	model.TypeSubtask:   "Task",
}

var azureToType = map[string]model.TaskType{
	"Feature":    model.TypeFeature,
	"Bug":        model.TypeBug,
	"User Story": model.TypeUserStory,
	"Task":       model.TypeTask,
	"Epic":       model.TypeEpic,
}

func mapAzureType(s string) model.TaskType {
	if t, ok := azureToType[s]; ok {
		return t
	}
	return model.TaskType(strings.ToLower(s))
}

// ── WIQL query builder ──────────────────────────────────────────────────

// buildWIQL constructs a WIQL query from a canopy filter.
// project scopes results to a single Azure DevOps project.
// iterPath is the iteration path resolved from filter.Sprint; empty means no
// sprint restriction.
func buildWIQL(filter config.Filter, project string, team []string, iterPath string) string {
	var clauses []string

	// Always scope to the configured project.
	if project != "" {
		clauses = append(clauses, fmt.Sprintf("[System.TeamProject] = %s", quote(project)))
	}

	// Types
	if len(filter.Types) > 0 {
		var azTypes []string
		for _, t := range filter.Types {
			if az, ok := typeToAzure[model.TaskType(t)]; ok {
				azTypes = append(azTypes, quote(az))
			}
		}
		if len(azTypes) > 0 {
			clauses = append(clauses,
				fmt.Sprintf("[System.WorkItemType] IN (%s)", strings.Join(azTypes, ", ")))
		}
	}

	// Status
	if len(filter.Status) > 0 {
		seen := map[string]bool{}
		var azStates []string
		for _, s := range filter.Status {
			for _, az := range stateToAzure[model.TaskState(s)] {
				if !seen[az] {
					seen[az] = true
					azStates = append(azStates, quote(az))
				}
			}
		}
		if len(azStates) > 0 {
			clauses = append(clauses,
				fmt.Sprintf("[System.State] IN (%s)", strings.Join(azStates, ", ")))
		}
	}

	// Updated since
	if filter.UpdatedSince != "" {
		if days, ok := config.UpdatedSinceDays(filter.UpdatedSince); ok {
			clauses = append(clauses,
				fmt.Sprintf("[System.ChangedDate] >= @today - %d", days))
		}
	}

	// Assignee
	if filter.Assignee == config.AssigneeMe {
		clauses = append(clauses, "[System.AssignedTo] = @me")
	} else if filter.Assignee == config.AssigneeNone {
		clauses = append(clauses, "[System.AssignedTo] = ''")
	} else if filter.Assignee != "" {
		clauses = append(clauses,
			fmt.Sprintf("[System.AssignedTo] = %s", quote(filter.Assignee)))
	} else if len(team) > 0 {
		// No specific assignee but team is configured — filter to team members.
		quoted := make([]string, len(team))
		for i, m := range team {
			quoted[i] = quote(m)
		}
		clauses = append(clauses,
			fmt.Sprintf("[System.AssignedTo] IN (%s)", strings.Join(quoted, ", ")))
	}

	// Sprint / iteration
	if iterPath != "" {
		clauses = append(clauses,
			fmt.Sprintf("[System.IterationPath] = %s", quote(iterPath)))
	}

	// Labels / tags
	for _, label := range filter.Labels {
		clauses = append(clauses,
			fmt.Sprintf("[System.Tags] CONTAINS %s", quote(label)))
	}

	where := ""
	if len(clauses) > 0 {
		where = " WHERE " + strings.Join(clauses, " AND ")
	}

	return "SELECT [System.Id] FROM WorkItems" + where + " ORDER BY [System.ChangedDate] DESC"
}

func quote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}
