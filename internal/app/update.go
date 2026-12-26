package app

import (
	"fmt"
	"log"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/alcxyz/canopy/internal/config"
	"github.com/alcxyz/canopy/internal/model"
	"github.com/alcxyz/canopy/internal/platform"
)

func (m Model) Init() tea.Cmd {
	if len(m.backends) == 0 {
		return nil
	}
	// The first load is started from Update so that its cancel function is
	// kept and a quick follow-up refresh can supersede it.
	return tea.Batch(
		func() tea.Msg { return refreshMsg{} },
		tickCmd(m.refreshInterval()),
		checkLatestVersion(m.version),
	)
}

func (m Model) refreshInterval() time.Duration {
	return time.Duration(m.cfg.RefreshSecs) * time.Second
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	m, cmd := m.update(msg)
	m.clampCursor()
	m.scrollToCursor()
	return m, cmd
}

func (m Model) update(msg tea.Msg) (Model, tea.Cmd) {
	if km, ok := msg.(tea.KeyMsg); ok {
		if km.String() == "ctrl+c" {
			return m, tea.Quit
		}
		// Overlays and text input intercept keys first.
		switch {
		case m.showHelp:
			return m.handleHelpKey(km)
		case m.showSplash:
			m.showSplash = false
			return m, nil
		case m.showDetail:
			return m.handleDetailKey(km)
		case m.showForm:
			return m.handleFormKey(km)
		case m.filtering:
			return m.handleFilterKey(km)
		}
		return m.handleKey(km)
	}

	switch msg := msg.(type) {
	case tasksLoadedMsg:
		return m.applyTasks(msg), nil

	case viewLoadedMsg:
		return m.applyView(msg), nil

	case taskCreatedMsg:
		m.form.submitting = false
		if msg.err != nil {
			m.form.err = msg.err.Error()
			return m, nil
		}
		m.showForm = false
		// Keep the ID on screen after the refresh: the new item can be in another
		// tab's list.
		cmd := m.refresh()
		m.createdMsg = fmt.Sprintf("Created %s #%s", msg.task.Type, msg.task.ID) // short, so load warnings still fit
		m.statusMsg = ""
		return m, cmd

	case iterationResolvedMsg:
		switch {
		case msg.formSeq != m.formSeq || !m.showForm:
			// The lookup belongs to a form that has since closed, or to a
			// profile that is no longer selected.
		case msg.err != nil:
			log.Printf("resolving current iteration: %v", msg.err)
		case m.form.values[formFieldIteration] == "":
			m.form.values[formFieldIteration] = msg.path
		}
		return m, nil

	case openResultMsg:
		if msg.err != nil {
			m.statusMsg = "open failed: " + msg.err.Error()
		}
		return m, nil

	case refreshMsg:
		return m, m.startLoad()

	case tickMsg:
		cmds := []tea.Cmd{tickCmd(m.refreshInterval())}
		if !m.loadingTasks {
			cmds = append(cmds, m.startLoad())
		}
		if m.viewOpen() && !m.loadingView {
			cmds = append(cmds, m.startViewLoad())
		}
		return m, tea.Batch(cmds...)

	case versionCheckMsg:
		m.latestVersion = msg.latest
		return m, nil

	case ggTimeoutMsg:
		m.prevKey = ""
		return m, nil

	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.ready = true
		return m, nil
	}

	return m, nil
}

// applyTasks stores the result of a task load. Profiles that failed keep
// their previously loaded tasks. While a view is open the status bar belongs
// to the view, so only the task data and error are updated.
func (m Model) applyTasks(msg tasksLoadedMsg) Model {
	if msg.seq != m.loadSeq {
		return m // superseded by a newer request
	}
	m.loadingTasks = false
	logFailures(msg.failures)

	var status string
	if m.allFailed(msg.failures) {
		m.err = msg.failures[0].err
		status = "Error: " + failureSummary(msg.failures)
	} else {
		failed := failedProfiles(msg.failures)
		m.myTasks = keepFailedProfiles(m.myTasks, msg.myTasks, failed)
		m.unassignedTasks = keepFailedProfiles(m.unassignedTasks, msg.unassignedTasks, failed)
		m.teamTasks = keepFailedProfiles(m.teamTasks, msg.teamTasks, failed)
		m.doneTasks = keepFailedProfiles(m.doneTasks, msg.doneTasks, failed)
		m.tasksLoadedAt = time.Now()
		if len(msg.failures) == 0 {
			m.loadedDays = msg.days
		} else {
			// Failed profiles keep data from the earlier, possibly narrower load.
			m.loadedDays = min(m.loadedDays, msg.days)
		}
		m.saveCachedTasks()
		m.err = nil // partial failures are reported in the status bar
		// Problems come first, because a narrow terminal cuts off the end.
		status = strings.TrimPrefix(fmt.Sprintf("%s · %d my · %d unassigned · %d team · %d done",
			loadNotes(msg.truncated, msg.failures),
			len(m.myTasks), len(m.unassignedTasks), len(m.teamTasks), len(m.doneTasks)), " · ")
	}
	m.tasksStatus = status
	if !m.viewOpen() {
		m.statusMsg = status
	}
	return m
}

// applyView stores the result of a view load.
func (m Model) applyView(msg viewLoadedMsg) Model {
	if msg.seq != m.viewSeq || !m.viewOpen() {
		return m
	}
	m.loadingView = false
	logFailures(msg.failures)

	if m.allFailed(msg.failures) {
		m.viewErr = msg.failures[0].err
		m.statusMsg = "Error: " + failureSummary(msg.failures)
		return m
	}
	m.viewTasks = keepFailedProfiles(m.viewTasks, msg.tasks, failedProfiles(msg.failures))
	m.viewErr = nil
	m.statusMsg = fmt.Sprintf("%s: %d tasks", m.cfg.Views[m.viewIdx].Name, len(m.viewTasks)) +
		loadNotes(msg.truncated, msg.failures)
	return m
}

func (m Model) allFailed(failures []profileFailure) bool {
	return len(failures) > 0 && len(failures) == len(m.backends)
}

func failedProfiles(failures []profileFailure) map[string]bool {
	failed := make(map[string]bool, len(failures))
	for _, f := range failures {
		failed[f.profile] = true
	}
	return failed
}

// loadNotes describes capped results and failed profiles for the status bar.
func loadNotes(truncated bool, failures []profileFailure) string {
	var s string
	if truncated {
		s += truncatedNote
	}
	if len(failures) > 0 {
		s += " · failed " + failureSummary(failures)
	}
	return s
}

// truncatedNote is appended to the status when a backend capped its results.
const truncatedNote = " · some results capped (newest kept)"

// keepFailedProfiles returns fresh plus the previous tasks of profiles whose
// refresh failed, so a failing profile keeps showing its last known data.
func keepFailedProfiles(prev, fresh []model.Task, failed map[string]bool) []model.Task {
	if len(failed) == 0 {
		return fresh
	}
	for _, t := range prev {
		if failed[t.Profile] {
			fresh = append(fresh, t)
		}
	}
	return fresh
}

func logFailures(failures []profileFailure) {
	for _, f := range failures {
		log.Printf("profile %q: %v", f.profile, f.err)
	}
}

func failureSummary(failures []profileFailure) string {
	s := fmt.Sprintf("%s: %v", failures[0].profile, failures[0].err)
	if len(failures) > 1 {
		s += fmt.Sprintf(" (+%d more, see log)", len(failures)-1)
	}
	return s
}

// refresh reloads the task tabs and, when one is open, the current view.
func (m *Model) refresh() tea.Cmd {
	if len(m.backends) == 0 {
		return nil
	}
	cmds := []tea.Cmd{m.startLoad()}
	if m.viewOpen() {
		cmds = append(cmds, m.startViewLoad())
	}
	return tea.Batch(cmds...)
}

func (m Model) handleKey(msg tea.KeyMsg) (Model, tea.Cmd) {
	key := msg.String()

	// gg — go to first item (vim-style double-g with timeout)
	if key == "g" {
		if m.prevKey == "g" && time.Since(m.prevKeyAt) < m.ggTimeout {
			m.cursor = 0
			m.prevKey = ""
			return m, nil
		}
		m.prevKey = "g"
		m.prevKeyAt = time.Now()
		return m, tea.Tick(m.ggTimeout, func(time.Time) tea.Msg { return ggTimeoutMsg{} })
	}
	m.prevKey = ""

	switch key {
	case "q":
		return m, tea.Quit

	// Overlays
	case "?":
		m.showHelp = true
	case "!":
		m.showSplash = true

	// Tab navigation
	case "h":
		if m.activeTab > 0 {
			return m, m.switchTab(m.activeTab - 1)
		}
	case "l":
		if m.activeTab < tabViews {
			return m, m.switchTab(m.activeTab + 1)
		}
	case "1", "2", "3", "4", "5":
		return m, m.switchTab(tab(key[0] - '1'))

	// List navigation
	case "j", "down":
		m.cursor++
	case "k", "up":
		m.cursor--
	case "G":
		m.cursor = m.listLen() - 1
	case "ctrl+d", "pgdown":
		m.cursor += m.pageStep(key)
	case "ctrl+u", "pgup":
		m.cursor -= m.pageStep(key)

	// Cycle filters
	case "f":
		if m.showsTasks() {
			m.doCycleFilter("date")
			return m, m.syncScope()
		}
	case "F":
		if m.showsTasks() {
			m.doCycleDateField()
		}
	case "d":
		if m.showsTasks() {
			m.doCycleFilter("assignee")
			return m, m.syncScope()
		}
	case "s":
		if m.showsTasks() {
			m.doCycleFilter("type")
			return m, m.syncScope()
		}
	case "t":
		if m.showsTasks() {
			m.doCycleFilter("tag")
			return m, m.syncScope()
		}

	// Text search
	case "/":
		if m.showsTasks() {
			m.filtering = true
			m.filterQuery = ""
		}

	// Clear filters / navigate back
	case "esc":
		switch {
		case m.hasFilters():
			m.clearFilters()
			return m, m.syncScope()
		case len(m.navStack) > 0:
			m.popNav()
		case m.viewOpen():
			m.closeView()
		}
	case "backspace":
		switch {
		case len(m.navStack) > 0:
			m.popNav()
		case m.viewOpen():
			m.closeView()
		}

	// Actions
	case "c":
		if m.activeTab != tabViews {
			return m, m.openCreateForm()
		}
	case "r":
		if len(m.backends) > 0 {
			m.statusMsg = "Refreshing..."
			return m, m.refresh()
		}
	case "enter":
		if m.activeTab == tabViews && !m.viewOpen() {
			return m, m.openView(m.cursor)
		}
		if t, ok := m.taskAtCursor(); ok {
			m.navStack = append(m.navStack, t)
			m.cursor = 0
		}
	case "i":
		if t, ok := m.taskAtCursor(); ok {
			m.showDetail = true
			m.detailTask = t
			m.detailRow = m.cursor
		}
	case " ":
		if t, ok := m.taskAtCursor(); ok {
			m.copyURL(t)
		}
	case "o":
		if t, ok := m.taskAtCursor(); ok && t.URL != "" {
			return m, openURL(t.URL)
		}
	case "[":
		m.navigateSibling(-1)
	case "]":
		m.navigateSibling(1)
	}

	return m, nil
}

// pageStep returns the cursor jump for paging keys: half a page for
// ctrl+d/ctrl+u, a full page otherwise.
func (m Model) pageStep(key string) int {
	rows := m.visibleRows()
	if key == "ctrl+d" || key == "ctrl+u" {
		return max(1, rows/2)
	}
	return rows
}

func (m Model) handleHelpKey(msg tea.KeyMsg) (Model, tea.Cmd) {
	switch msg.String() {
	case "?", "esc", "q":
		m.showHelp = false
	}
	return m, nil
}

func (m Model) handleDetailKey(msg tea.KeyMsg) (Model, tea.Cmd) {
	switch msg.String() {
	case "esc", "q":
		m.showDetail = false
	case "enter":
		m.showDetail = false
		m.navStack = append(m.navStack, m.detailTask)
		m.cursor = 0
	case "[":
		m.moveDetail(-1)
	case "]":
		m.moveDetail(1)
	case "o":
		if m.detailTask.URL != "" {
			return m, openURL(m.detailTask.URL)
		}
	case " ":
		m.copyURL(m.detailTask)
		m.showDetail = false
	}
	return m, nil
}

func (m Model) handleFilterKey(msg tea.KeyMsg) (Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.filtering = false
		m.filterQuery = ""
		m.cursor = 0
		return m, m.syncScope() // this may have been the last filter
	case "enter":
		m.filtering = false
		m.cursor = 0
		return m, m.syncScope() // the search may have been emptied
	case "backspace":
		m.filterQuery = dropLastRune(m.filterQuery)
	default:
		m.filterQuery += string(msg.Runes)
	}
	m.cursor = 0
	return m, nil
}

func (m *Model) copyURL(t model.Task) {
	if t.URL == "" {
		return
	}
	if err := platform.CopyToClipboard(t.URL); err != nil {
		m.statusMsg = "copy failed: " + err.Error()
		return
	}
	m.statusMsg = "copied URL to clipboard"
}

// ── Cursor and scrolling ────────────────────────────────────────────────

func (m *Model) clampCursor() {
	m.cursor = max(0, min(m.cursor, m.listLen()-1))
}

// scrollToCursor adjusts the scroll offset so the cursor row is visible.
func (m *Model) scrollToCursor() {
	rows := m.visibleRows()
	if m.cursor < m.offset {
		m.offset = m.cursor
	}
	if m.cursor >= m.offset+rows {
		m.offset = m.cursor - rows + 1
	}
	m.offset = max(0, min(m.offset, m.listLen()-rows))
}

// ── Tabs, views and navigation ──────────────────────────────────────────

// switchTab shows another tab with the filters it had when it was last shown.
// Drill-downs and open views, including a view's filters, are left behind.
func (m *Model) switchTab(next tab) tea.Cmd {
	m.closeView()
	m.tabFilters[m.activeTab] = m.filterState
	m.activeTab = next
	m.filterState = m.tabFilters[next]
	m.cursor = 0
	m.navStack = nil
	m.saveState()
	return m.syncScope()
}

// viewOpen reports whether a configured view's tasks are being shown.
func (m Model) viewOpen() bool {
	return m.activeTab == tabViews && m.viewIdx >= 0 && m.viewIdx < len(m.cfg.Views)
}

// showsTasks reports whether the active tab is showing a task list.
func (m Model) showsTasks() bool {
	return m.activeTab != tabViews || m.viewOpen()
}

func (m *Model) openView(idx int) tea.Cmd {
	if idx < 0 || idx >= len(m.cfg.Views) {
		return nil
	}
	m.viewIdx = idx
	m.viewTasks = nil
	m.cursor = 0
	if len(m.backends) == 0 {
		return nil
	}
	m.statusMsg = fmt.Sprintf("Loading %s...", m.cfg.Views[idx].Name)
	return m.startViewLoad()
}

// closeView returns to the view list, dropping any pending view load.
func (m *Model) closeView() {
	if m.viewIdx < 0 {
		return
	}
	m.navStack = nil
	m.filterState = filterState{} // including the date field
	m.cursor = m.viewIdx
	m.viewIdx = -1
	m.viewTasks = nil
	m.viewErr = nil
	m.viewSeq++
	m.loadingView = false
	if m.cancelView != nil {
		m.cancelView()
		m.cancelView = nil
	}
	m.statusMsg = m.tasksStatus
}

func (m *Model) popNav() {
	m.navStack = m.navStack[:len(m.navStack)-1]
	m.cursor = 0
}

func (m Model) listLen() int {
	if !m.showsTasks() {
		return len(m.cfg.Views)
	}
	return len(m.currentTasks())
}

func (m Model) taskAtCursor() (model.Task, bool) {
	if !m.showsTasks() {
		return model.Task{}, false
	}
	tasks := m.currentTasks()
	if m.cursor < 0 || m.cursor >= len(tasks) {
		return model.Task{}, false
	}
	return tasks[m.cursor], true
}

// tabTasks returns the unfiltered top-level task list for the active tab.
func (m Model) tabTasks() []model.Task {
	switch m.activeTab {
	case tabMyTasks:
		return m.myTasks
	case tabUnassigned:
		return m.unassignedTasks
	case tabTeam:
		return m.teamTasks
	case tabDone:
		return m.doneTasks
	case tabViews:
		return m.viewTasks
	}
	return nil
}

// levelTasks returns the unfiltered tasks at a navigation depth: the tab's
// list at depth 0, otherwise the children of navStack[depth-1].
func (m Model) levelTasks(depth int) []model.Task {
	if depth <= 0 {
		return m.tabTasks()
	}
	return m.childTasks(m.navStack[depth-1])
}

// currentTasks returns the filtered tasks at the current navigation level.
func (m Model) currentTasks() []model.Task {
	return m.filteredTasks(m.levelTasks(len(m.navStack)))
}

// taskKey identifies a work item across profiles. IDs are only unique within
// one tracker, so two organizations can both have a task 42.
type taskKey struct {
	tracker string
	id      string
}

// keyFor returns the key of the work item id as seen from the named profile.
// Azure DevOps numbers work items per organization, so profiles for different
// projects in one organization share keys and links between them resolve. Any
// other profile is its own tracker.
func (m Model) keyFor(profile, id string) taskKey {
	for _, p := range m.cfg.Profiles {
		if p.Name == profile && p.Backend == config.BackendAzureBoards {
			return taskKey{tracker: "azure-boards/" + strings.ToLower(p.Org), id: id}
		}
	}
	return taskKey{tracker: "profile/" + profile, id: id}
}

// childTasks returns all loaded tasks whose parent is the given task,
// deduplicated across the task lists. View results come first because an
// open view is usually fresher than the task tabs.
func (m Model) childTasks(parent model.Task) []model.Task {
	parentKey := m.keyFor(parent.Profile, parent.ID)
	seen := make(map[taskKey]bool)
	var children []model.Task
	for _, list := range [][]model.Task{m.viewTasks, m.myTasks, m.unassignedTasks, m.teamTasks, m.doneTasks} {
		for _, t := range list {
			if t.ParentID != parent.ID || m.keyFor(t.Profile, t.ParentID) != parentKey {
				continue
			}
			if key := m.keyFor(t.Profile, t.ID); !seen[key] {
				seen[key] = true
				children = append(children, t)
			}
		}
	}
	return children
}

// navigateSibling replaces the top of the navStack with the previous or next
// sibling task (delta = -1 or +1).
func (m *Model) navigateSibling(delta int) {
	depth := len(m.navStack)
	if depth == 0 {
		return
	}
	siblings := m.filteredTasks(m.levelTasks(depth - 1))
	i := m.siblingIndex(siblings, m.navStack[depth-1])
	if next := i + delta; i >= 0 && next >= 0 && next < len(siblings) {
		m.navStack[depth-1] = siblings[next]
		m.cursor = 0
	}
}

// moveDetail shows the task delta rows away from the displayed one. A refresh
// can move rows under the open overlay, so the displayed task is looked up when
// it is no longer in its row. If it is gone, its neighbours are the rows around
// its old place.
func (m *Model) moveDetail(delta int) {
	tasks := m.currentTasks()
	i := m.detailRow
	inRow := i < len(tasks) && tasks[i].ID == m.detailTask.ID && tasks[i].Profile == m.detailTask.Profile
	if !inRow {
		i = m.siblingIndex(tasks, m.detailTask)
	}
	next := i + delta
	if i < 0 {
		next = min(m.detailRow, len(tasks)) // the task that followed the removed one
		if delta < 0 {
			next--
		}
	}
	switch {
	case next >= 0 && next < len(tasks):
		m.detailTask = tasks[next]
		m.cursor, m.detailRow = next, next
	case i >= 0:
		m.cursor, m.detailRow = i, i
	}
}

// siblingIndex returns the position of current in siblings, or -1. A task can
// be loaded by several profiles, so its own profile's copy is preferred; after
// a refresh only another profile's copy may be left.
func (m Model) siblingIndex(siblings []model.Task, current model.Task) int {
	fallback := -1
	key := m.keyFor(current.Profile, current.ID)
	for i, t := range siblings {
		if t.ID != current.ID {
			continue
		}
		if t.Profile == current.Profile {
			return i
		}
		if fallback < 0 && m.keyFor(t.Profile, t.ID) == key {
			fallback = i
		}
	}
	return fallback
}
