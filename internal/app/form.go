package app

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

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
	formFieldProfile // last, because it is part of the fixed footer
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
	if !m.formFits() && key != "esc" {
		return m, nil // never edit or submit what the terminal cannot show
	}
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

const (
	formMinWidth  = 35 // fits a label and the longest type; see formWidth
	formFrameRows = 4  // border and padding
	formBodyRows  = 15 // everything above the footer
)

// renderForm fits the form to the terminal, because Bubble Tea would cut a view
// that is too tall. The footer is always shown and the fields above it scroll
// to keep the focused one visible.
func (m Model) renderForm() string {
	if !m.formFits() {
		msg := lipgloss.NewStyle().Width(max(1, m.width)).MaxHeight(max(1, m.height)).
			Render("Enlarge the terminal to create a work item, or press esc to cancel.")
		return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, msg)
	}

	footer := m.formFooter()
	body, focused := m.formBody()
	rows := min(len(body), m.height-formFrameRows-lipgloss.Height(footer))
	top := max(0, min(focused-rows/2, len(body)-rows))
	content := strings.Join(body[top:top+rows], "\n") + "\n" + footer

	box := ui.BorderStyle.Width(m.formWidth()).Render(content)
	return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, box)
}

func (m Model) formWidth() int {
	return min(72, m.width-4)
}

// formFits reports whether the terminal has room for the frame, one field, the
// whole destination and a one-line error.
func (m Model) formFits() bool {
	return m.formWidth() >= formMinWidth && m.formErrorRows() >= 1
}

// formErrorRows returns how many rows an error may take. It grows with the
// terminal, but leaves room for the destination and at least one field.
func (m Model) formErrorRows() int {
	fixed := formFrameRows + lipgloss.Height(m.formDestination()) + lipgloss.Height(formHint(m.formWidth()))
	return min(max(1, m.height-fixed-formBodyRows-1), m.height-fixed-2)
}

// formBody returns the rows above the footer, one line each, and the index of
// the focused one.
func (m Model) formBody() ([]string, int) {
	f := m.form
	inner := m.formWidth() - 4
	rows := []string{ui.TitleStyle.Render("  Create work item"), ""}
	focused := 0
	for i, spec := range formFieldSpecs[:formFieldProfile] {
		switch i {
		case formFieldTags:
			rows = append(rows, "", ui.DimStyle.Render("  -- Delivery plan --"))
		case formFieldIteration:
			rows = append(rows, "")
		}
		if f.field == i {
			focused = len(rows)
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
			value = f.textInput(i, inner-18) // label 17, cursor 1
		}
		rows = append(rows, f.row(spec.label, value, f.field == i))
	}

	// Parent (read-only)
	parent := "none"
	if f.parent != nil {
		parent = fmt.Sprintf("#%s %s", oneLine(f.parent.ID), oneLine(f.parent.Title))
	}
	rows = append(rows, f.row("Parent", ui.DimStyle.Render(truncate(parent, inner-17)), false))
	if f.field == formFieldProfile {
		focused = len(rows) - 1 // keep the rows next to the footer in view
	}
	return rows, focused
}

// formFooter renders the part of the form that never scrolls: the destination,
// an error or progress line, and the key hint.
func (m Model) formFooter() string {
	f := m.form
	inner := m.formWidth() - 4
	parts := []string{m.formDestination()}
	if f.err != "" {
		lines := strings.Split(lipgloss.NewStyle().Width(inner).Render("  "+oneLine(f.err)), "\n")
		lines = lines[:min(len(lines), m.formErrorRows())]
		parts = append(parts, "", ui.OverdueStyle.Render(strings.Join(lines, "\n")))
	} else if f.submitting {
		parts = append(parts, "", ui.StatusStyle.Render("  submitting..."))
	}
	return strings.Join(append(parts, formHint(m.formWidth())), "\n")
}

// formDestination renders the profile row. It is wrapped rather than shortened,
// because a shortened one can look the same for two organizations.
func (m Model) formDestination() string {
	row := m.form.row("Profile", m.form.profileValue(), m.form.field == formFieldProfile)
	return lipgloss.NewStyle().Width(max(1, m.formWidth()-4)).Render(row)
}

func formHint(width int) string {
	return lipgloss.NewStyle().Width(max(1, width-4)).
		Render("\n" + ui.DimStyle.Render("  ctrl+s submit  esc cancel  tab next field"))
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
	return style.Render(fmt.Sprintf("  %-14s ", label)) + value
}

// textInput renders the last line of a field's value, scrolled to fit width.
// It never takes more than width cells, not counting the cursor.
func (f createForm) textInput(field, width int) string {
	width = max(1, width)
	text := ui.PlainText(f.values[field])
	if i := strings.LastIndexByte(text, '\n'); i >= 0 {
		text = text[i+1:]
	}
	text = ui.LineText(text) // tabs would be expanded after measuring
	if extra := ansi.StringWidth(text) - width; extra > 0 {
		cut := ansi.TruncateLeft(text, extra, "")
		if ansi.StringWidth(cut) > width { // the cut fell inside a wide character
			cut = ansi.TruncateLeft(text, extra+1, "")
		}
		text = cut
	}

	if f.field == field {
		return text + ui.FilterStyle.Render("█")
	}
	if text == "" {
		return ui.DimStyle.Render("—")
	}
	return text
}
