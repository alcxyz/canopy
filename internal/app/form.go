package app

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/alcxyz/canopy/internal/backend"
	"github.com/alcxyz/canopy/internal/model"
	"github.com/alcxyz/canopy/internal/ui"
)

// formTypes lists the work item types available for creation.
var formTypes = []model.TaskType{
	model.TypeFeature,
	model.TypeUserStory,
	model.TypeBug,
	model.TypeTask,
}

const (
	formFieldType = iota
	formFieldTitle
	formFieldDesc
	formFieldTags
	formFieldStartDate
	formFieldTargetDate
	formFieldAcceptCriteria
	formFieldIteration
	formFieldAssignee
	formFieldProfile // last, so that it stays visible; see formFooter
	formFieldCount   // sentinel
)

// formFieldSpecs describes how each form field is labelled and edited.
var formFieldSpecs = [formFieldCount]struct {
	label     string
	multiline bool // enter inserts a newline instead of moving on
	date      bool // must be empty or YYYY-MM-DD
}{
	formFieldType:           {label: "Type"},
	formFieldTitle:          {label: "Title"},
	formFieldDesc:           {label: "Description", multiline: true},
	formFieldTags:           {label: "Tags"},
	formFieldStartDate:      {label: "Start Date", date: true},
	formFieldTargetDate:     {label: "End Date", date: true},
	formFieldAcceptCriteria: {label: "Criteria", multiline: true},
	formFieldIteration:      {label: "Sprint"},
	formFieldAssignee:       {label: "Assignee"},
	formFieldProfile:        {label: "Profile"},
}

// destination is a profile that work items can be created in.
type destination struct {
	creator backend.TaskCreator
	profile string
	label   string // profile name with its organization and project
}

// createForm holds the state of the create-work-item overlay.
type createForm struct {
	field      int
	typeIdx    int // index into formTypes
	values     [formFieldCount]string
	err        string
	submitting bool

	destinations []destination
	destIdx      int         // index into destinations, or -1 until one is chosen
	parent       *model.Task // parent work item, when created from a drill-down
}

// dropLastRune removes the final rune, keeping multi-byte characters intact.
func dropLastRune(s string) string {
	_, size := utf8.DecodeLastRuneInString(s)
	return s[:len(s)-size]
}

// ── Form key handling ──────────────────────────────────────────────────

func (m Model) handleFormKey(msg tea.KeyMsg) (Model, tea.Cmd) {
	f := &m.form
	if f.submitting {
		return m, nil // ignore input while submitting
	}

	key := msg.String()
	switch key {
	case "esc":
		m.showForm = false
		return m, nil
	case "ctrl+s":
		if err := f.validate(); err != "" {
			f.err = err
			return m, nil
		}
		f.err = ""
		if !m.destinationFits() {
			f.err = "enlarge the terminal to see the profile"
			return m, nil
		}
		f.submitting = true
		return m, createTask(*f)
	case "tab":
		f.field = (f.field + 1) % formFieldCount
		return m, nil
	case "shift+tab":
		f.field = (f.field - 1 + formFieldCount) % formFieldCount
		return m, nil
	}

	if f.field == formFieldProfile {
		n := len(f.destinations)
		switch key {
		case "left", "h":
			return m, m.setDestination((max(f.destIdx, 0) - 1 + n) % n)
		case "right", "l":
			return m, m.setDestination((f.destIdx + 1) % n)
		}
		return m, nil
	}
	if f.field == formFieldType {
		switch key {
		case "left", "h":
			f.typeIdx = (f.typeIdx - 1 + len(formTypes)) % len(formTypes)
		case "right", "l":
			f.typeIdx = (f.typeIdx + 1) % len(formTypes)
		}
		return m, nil
	}

	value := &f.values[f.field]
	switch key {
	case "backspace":
		*value = dropLastRune(*value)
	case "enter":
		if formFieldSpecs[f.field].multiline {
			*value += "\n"
		} else if f.field < formFieldCount-1 {
			f.field++
		}
	default:
		*value += string(msg.Runes)
	}
	return m, nil
}

// validate returns a message describing the first invalid field, or "".
func (f createForm) validate() string {
	if f.destIdx < 0 {
		return "choose a profile with left/right"
	}
	if strings.TrimSpace(f.values[formFieldTitle]) == "" {
		return "title is required"
	}
	for i, spec := range formFieldSpecs {
		if !spec.date || f.values[i] == "" {
			continue
		}
		if _, err := time.Parse(time.DateOnly, f.values[i]); err != nil {
			return strings.ToLower(spec.label) + " must be YYYY-MM-DD"
		}
	}
	return ""
}

// openCreateForm opens the create overlay. Items created while drilled into
// a task become its children and are created in that task's profile. Otherwise
// the profile has to be chosen when there are several, because a silent default
// could send the text to the wrong organization.
func (m *Model) openCreateForm() tea.Cmd {
	var parent *model.Task
	if n := len(m.navStack); n > 0 {
		p := m.navStack[n-1]
		parent = &p
	}

	destinations := m.destinationsFor(parent)
	if len(destinations) == 0 {
		if parent != nil {
			m.statusMsg = fmt.Sprintf("profile %q cannot create work items", parent.Profile)
		} else {
			m.statusMsg = "no configured backend can create work items"
		}
		return nil
	}

	m.form = createForm{
		field:        formFieldProfile,
		typeIdx:      defaultFormTypeIndex(parent),
		destinations: destinations,
		destIdx:      -1,
		parent:       parent,
	}
	m.showForm = true
	m.formSeq++ // ignore sprint lookups of an earlier form
	if len(destinations) > 1 {
		return nil
	}
	m.form.field = formFieldTitle
	return m.setDestination(0)
}

// setDestination selects the profile to create in and fills in its default
// assignee and current sprint. Values entered for a previously selected profile
// are dropped, since people and sprints differ between projects.
func (m *Model) setDestination(idx int) tea.Cmd {
	f := &m.form
	if idx == f.destIdx {
		return nil
	}
	if f.destIdx >= 0 {
		f.values[formFieldAssignee] = ""
		f.values[formFieldIteration] = ""
	}
	f.destIdx = idx
	dest := f.destinations[idx]
	if f.values[formFieldAssignee] == "" {
		f.values[formFieldAssignee] = m.defaultAssignee(dest.profile)
	}
	m.formSeq++
	return resolveIteration(dest.creator, m.formSeq)
}

// destinationsFor returns the profiles that can create a child of parent, or a
// top-level item when parent is nil.
func (m Model) destinationsFor(parent *model.Task) []destination {
	var out []destination
	for _, b := range m.backends {
		creator, ok := b.(backend.TaskCreator)
		if !ok || (parent != nil && b.Name() != parent.Profile) {
			continue
		}
		out = append(out, destination{creator: creator, profile: b.Name(), label: m.profileLabel(b.Name())})
	}
	return out
}

// profileLabel names a profile together with where its work items live.
func (m Model) profileLabel(profile string) string {
	for _, p := range m.cfg.Profiles {
		if p.Name == profile && p.Org != "" {
			return fmt.Sprintf("%s (%s/%s)", p.Name, p.Org, p.Project)
		}
	}
	return profile
}

// defaultAssignee returns the first team member of the named profile.
func (m Model) defaultAssignee(profile string) string {
	for _, p := range m.cfg.Profiles {
		if p.Name == profile && len(p.Team) > 0 {
			return p.Team[0]
		}
	}
	return ""
}

func defaultFormTypeIndex(parent *model.Task) int {
	if parent == nil {
		return 0 // Feature
	}
	child := map[model.TaskType]model.TaskType{
		model.TypeEpic:      model.TypeFeature,
		model.TypeFeature:   model.TypeUserStory,
		model.TypeUserStory: model.TypeTask,
	}[parent.Type]
	for i, t := range formTypes {
		if t == child {
			return i
		}
	}
	return 0
}

// ── Form rendering ─────────────────────────────────────────────────────

func (m Model) renderForm() string {
	f := m.form
	w := m.formWidth()
	fieldW := w - 22 // padding 4, label 17, cursor 1; longer rows would wrap

	var b strings.Builder
	b.WriteString(ui.TitleStyle.Render("  Create work item") + "\n\n")

	for i, spec := range formFieldSpecs[:formFieldProfile] {
		switch i {
		case formFieldTags:
			b.WriteString("\n" + ui.DimStyle.Render("  -- Delivery plan --") + "\n")
		case formFieldIteration:
			b.WriteString("\n")
		}

		var value string
		switch {
		case i == formFieldType:
			value = string(formTypes[f.typeIdx])
			if f.field == i {
				value = "< " + value + " >"
			}
		case spec.date && f.values[i] == "" && f.field != i:
			value = ui.DimStyle.Render("YYYY-MM-DD")
		default:
			value = f.textInput(i, fieldW)
		}
		b.WriteString(f.row(spec.label, value, f.field == i))
	}

	// Parent (read-only)
	parentLabel := ui.DimStyle.Render("none")
	if f.parent != nil {
		parentLabel = ui.DimStyle.Render(fmt.Sprintf("#%s %s", oneLine(f.parent.ID), truncate(f.parent.Title, 40)))
	}
	b.WriteString(f.row("Parent", parentLabel, false))
	b.WriteString(m.formFooter())

	box := ui.BorderStyle.Width(w).Render(b.String())
	return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, box)
}

func (m Model) formWidth() int {
	return min(72, m.width-4)
}

// formFooter renders the destination and everything below it. Bubble Tea drops
// lines from the top of a view that is too tall, so the footer stays visible.
// The destination is wrapped rather than shortened, because a shortened one can
// look the same for two organizations.
func (m Model) formFooter() string {
	f := m.form
	w := m.formWidth()
	var b strings.Builder
	b.WriteString(f.row("Profile", f.profileValue(), f.field == formFieldProfile))

	if f.err != "" {
		// Keep the rest of the form on screen: it takes 23 rows without the error.
		lines := strings.Split(lipgloss.NewStyle().Width(max(1, w-4)).Render("  "+oneLine(f.err)), "\n")
		lines = lines[:min(len(lines), max(1, m.height-23))]
		b.WriteString("\n" + ui.OverdueStyle.Render(strings.Join(lines, "\n")))
	}
	if f.submitting {
		b.WriteString("\n" + ui.StatusStyle.Render("  submitting..."))
	}

	b.WriteString("\n\n")
	b.WriteString(ui.DimStyle.Render("  ctrl+s submit  esc cancel  tab next field"))
	return b.String()
}

// destinationFits reports whether the terminal shows the whole destination.
func (m Model) destinationFits() bool {
	w := m.formWidth()
	return w >= 20 && lipgloss.Height(ui.BorderStyle.Width(w).Render(m.formFooter())) <= m.height
}

// profileValue renders the selected destination, or a prompt to choose one.
func (f createForm) profileValue() string {
	value := "choose one"
	if f.destIdx >= 0 {
		value = oneLine(f.destinations[f.destIdx].label)
	}
	switch {
	case f.field == formFieldProfile && len(f.destinations) > 1:
		return "< " + value + " >"
	case f.destIdx < 0:
		return ui.OverdueStyle.Render(value)
	}
	return value
}

func (f createForm) row(label, value string, focused bool) string {
	style := ui.DimStyle
	if focused {
		style = ui.FilterStyle
	}
	return style.Render(fmt.Sprintf("  %-14s ", label)) + value + "\n"
}

// textInput renders the last line of a field's value, scrolled to fit width.
// At least one character is shown, however narrow the terminal is.
func (f createForm) textInput(field, width int) string {
	width = max(1, width)
	text := ui.PlainText(f.values[field])
	if i := strings.LastIndexByte(text, '\n'); i >= 0 {
		text = text[i+1:]
	}
	if r := []rune(text); len(r) > width {
		text = string(r[len(r)-width:])
	}

	if f.field == field {
		return text + ui.FilterStyle.Render("█")
	}
	if text == "" {
		return ui.DimStyle.Render("—")
	}
	return text
}
