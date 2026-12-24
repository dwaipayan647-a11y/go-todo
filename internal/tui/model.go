package tui

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"go-todo/internal/audio"
	"go-todo/internal/db"
	"go-todo/internal/reminder"
)

type viewMode int

const (
	modeList viewMode = iota
	modeAdd
	modeEdit
	modeConfirmDone
	modeAskDeleteAfterDone
	modeConfirmDelete
	modeStorageWarning
)

type filterMode int

const (
	filterAll filterMode = iota
	filterPending
	filterDone
)

func (f filterMode) String() string {
	switch f {
	case filterPending:
		return "Pending"
	case filterDone:
		return "Done"
	default:
		return "All"
	}
}

type reminderTickMsg time.Time

type remindersFiredMsg struct {
	tasks []db.Task
	err   error
}

type alarmDoneMsg struct {
	err error
}

// Model is the Bubble Tea model for the go-todo TUI.
type Model struct {
	store *db.Store

	tasks      []db.Task
	cursor     int
	filter     filterMode
	mode       viewMode
	targetTask db.Task // task targeted by edit/done/delete modals

	inputs     []textinput.Model
	focusIndex int
	formErr    string

	dbSizeBytes      int64
	overStorageLimit bool
	storageWarned    bool

	alarmBanner string
	statusMsg   string
	width       int
	height      int
}

// NewModel creates a new TUI model backed by store.
func NewModel(store *db.Store) Model {
	m := Model{
		store:  store,
		mode:   modeList,
		filter: filterAll,
		inputs: makeFormInputs(),
	}
	_ = m.reload()
	if m.overStorageLimit {
		m.mode = modeStorageWarning
		m.storageWarned = true
	}
	return m
}

func makeFormInputs() []textinput.Model {
	title := textinput.New()
	title.Placeholder = "Task title (required)"
	title.CharLimit = 200
	title.Width = 52

	notes := textinput.New()
	notes.Placeholder = "Optional notes"
	notes.CharLimit = 500
	notes.Width = 52

	remind := textinput.New()
	remind.Placeholder = "YYYY-MM-DD HH:MM, HH:MM, or +15m (optional)"
	remind.CharLimit = 40
	remind.Width = 52

	return []textinput.Model{title, notes, remind}
}

func (m *Model) reload() error {
	tasks, err := m.store.ListTasks()
	if err != nil {
		m.statusMsg = fmt.Sprintf("Error loading tasks: %v", err)
		return err
	}
	m.tasks = tasks

	over, size, err := m.store.IsOverStorageLimit()
	if err == nil {
		m.dbSizeBytes = size
		m.overStorageLimit = over
	}

	vis := m.visibleTasks()
	if m.cursor >= len(vis) {
		m.cursor = max(0, len(vis)-1)
	}
	return nil
}

func (m Model) visibleTasks() []db.Task {
	if m.filter == filterAll {
		return m.tasks
	}
	out := make([]db.Task, 0, len(m.tasks))
	for _, t := range m.tasks {
		if m.filter == filterPending && !t.Done {
			out = append(out, t)
		} else if m.filter == filterDone && t.Done {
			out = append(out, t)
		}
	}
	return out
}

func (m Model) selectedTask() (db.Task, bool) {
	vis := m.visibleTasks()
	if len(vis) == 0 || m.cursor < 0 || m.cursor >= len(vis) {
		return db.Task{}, false
	}
	return vis[m.cursor], true
}

// Init starts the periodic reminder check ticker.
func (m Model) Init() tea.Cmd {
	return tea.Batch(
		m.checkRemindersCmd(),
		tickReminders(),
	)
}

func tickReminders() tea.Cmd {
	return tea.Tick(15*time.Second, func(t time.Time) tea.Msg {
		return reminderTickMsg(t)
	})
}

func (m Model) checkRemindersCmd() tea.Cmd {
	store := m.store
	return func() tea.Msg {
		// Fire without blocking on sound inside the DB check; play sound in its own Cmd.
		due, err := reminder.CheckAndFire(store, time.Now(), false)
		return remindersFiredMsg{tasks: due, err: err}
	}
}

func playAlarmCmd() tea.Cmd {
	return func() tea.Msg {
		return alarmDoneMsg{err: audio.PlayAlarm()}
	}
}

// Update handles incoming Bubble Tea messages.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		return m, nil

	case reminderTickMsg:
		return m, tea.Batch(m.checkRemindersCmd(), tickReminders())

	case remindersFiredMsg:
		if msg.err != nil {
			m.statusMsg = fmt.Sprintf("Reminder check error: %v", msg.err)
			return m, nil
		}
		if len(msg.tasks) > 0 {
			titles := make([]string, 0, len(msg.tasks))
			for _, t := range msg.tasks {
				titles = append(titles, t.Title)
			}
			m.alarmBanner = fmt.Sprintf("ALARM REMINDER: %s", strings.Join(titles, " | "))
			_ = m.reload()
			return m, playAlarmCmd()
		}
		return m, nil

	case alarmDoneMsg:
		if msg.err != nil {
			m.statusMsg = fmt.Sprintf("Audio error: %v", msg.err)
		}
		return m, nil

	case tea.KeyMsg:
		if msg.String() == "ctrl+c" {
			return m, tea.Quit
		}

		switch m.mode {
		case modeList:
			return m.updateList(msg)
		case modeAdd, modeEdit:
			return m.updateForm(msg)
		case modeConfirmDone:
			return m.updateConfirmDone(msg)
		case modeAskDeleteAfterDone:
			return m.updateAskDeleteAfterDone(msg)
		case modeConfirmDelete:
			return m.updateConfirmDelete(msg)
		case modeStorageWarning:
			return m.updateStorageWarning(msg)
		}
	}

	return m, nil
}

func (m Model) updateList(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	vis := m.visibleTasks()
	switch msg.String() {
	case "q":
		return m, tea.Quit

	case "up", "k":
		if m.cursor > 0 {
			m.cursor--
		}

	case "down", "j":
		if m.cursor < len(vis)-1 {
			m.cursor++
		}

	case "a", "n":
		m.mode = modeAdd
		m.formErr = ""
		m.inputs = makeFormInputs()
		m.focusIndex = 0
		m.inputs[0].Focus()
		return m, textinput.Blink

	case "e":
		t, ok := m.selectedTask()
		if !ok {
			m.statusMsg = "No task selected to edit."
			return m, nil
		}
		m.mode = modeEdit
		m.targetTask = t
		m.formErr = ""
		m.inputs = makeFormInputs()
		m.inputs[0].SetValue(t.Title)
		m.inputs[1].SetValue(t.Notes)
		if t.RemindAt != nil {
			m.inputs[2].SetValue(t.RemindAt.Local().Format("2006-01-02 15:04"))
		}
		m.focusIndex = 0
		m.inputs[0].Focus()
		return m, textinput.Blink

	case " ", "enter":
		t, ok := m.selectedTask()
		if !ok {
			return m, nil
		}
		if !t.Done {
			m.targetTask = t
			m.mode = modeConfirmDone
			return m, nil
		}
		// Unmark done directly
		if err := m.store.SetDone(t.ID, false); err != nil {
			m.statusMsg = fmt.Sprintf("Failed to update task: %v", err)
			return m, nil
		}
		_ = m.reload()
		m.statusMsg = fmt.Sprintf("Marked %q as pending.", t.Title)
		return m, nil

	case "d", "x":
		t, ok := m.selectedTask()
		if !ok {
			m.statusMsg = "No task selected to delete."
			return m, nil
		}
		m.targetTask = t
		m.mode = modeConfirmDelete
		return m, nil

	case "f":
		m.filter = (m.filter + 1) % 3
		m.cursor = 0
		m.statusMsg = fmt.Sprintf("Filter: %s", m.filter)

	case "p":
		m.mode = modeStorageWarning
		return m, nil

	case "t":
		m.statusMsg = "Playing test alarm tone (sine wave)..."
		return m, playAlarmCmd()

	case "c", "esc":
		m.alarmBanner = ""
		m.statusMsg = ""
	}
	return m, nil
}

func (m Model) updateForm(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.mode = modeList
		m.formErr = ""
		return m, nil

	case "ctrl+s":
		return m.saveForm()

	case "tab", "down":
		m.focusIndex = (m.focusIndex + 1) % len(m.inputs)
		return m, m.syncFocus()

	case "shift+tab", "up":
		m.focusIndex = (m.focusIndex - 1 + len(m.inputs)) % len(m.inputs)
		return m, m.syncFocus()

	case "enter":
		if m.focusIndex < len(m.inputs)-1 {
			m.focusIndex++
			return m, m.syncFocus()
		}
		return m.saveForm()
	}

	var cmd tea.Cmd
	m.inputs[m.focusIndex], cmd = m.inputs[m.focusIndex].Update(msg)
	return m, cmd
}

func (m *Model) syncFocus() tea.Cmd {
	cmds := make([]tea.Cmd, len(m.inputs))
	for i := range m.inputs {
		if i == m.focusIndex {
			cmds[i] = m.inputs[i].Focus()
		} else {
			m.inputs[i].Blur()
		}
	}
	return tea.Batch(cmds...)
}

func (m Model) saveForm() (tea.Model, tea.Cmd) {
	title := strings.TrimSpace(m.inputs[0].Value())
	notes := strings.TrimSpace(m.inputs[1].Value())
	remindRaw := strings.TrimSpace(m.inputs[2].Value())

	if title == "" {
		m.formErr = "Title is required."
		return m, nil
	}

	var remindAt *time.Time
	if remindRaw != "" {
		parsed, err := ParseReminderTime(remindRaw, time.Now())
		if err != nil {
			m.formErr = err.Error()
			return m, nil
		}
		remindAt = &parsed
	}

	if m.mode == modeAdd {
		if _, err := m.store.AddTask(title, notes, remindAt); err != nil {
			m.formErr = fmt.Sprintf("Failed to add task: %v", err)
			return m, nil
		}
		m.statusMsg = fmt.Sprintf("Added task %q.", title)
	} else {
		if err := m.store.UpdateTask(m.targetTask.ID, title, notes, remindAt); err != nil {
			m.formErr = fmt.Sprintf("Failed to update task: %v", err)
			return m, nil
		}
		m.statusMsg = fmt.Sprintf("Updated task %q.", title)
	}

	m.mode = modeList
	m.formErr = ""
	_ = m.reload()
	if m.overStorageLimit && !m.storageWarned {
		m.mode = modeStorageWarning
		m.storageWarned = true
	}
	return m, nil
}

func (m Model) updateConfirmDone(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch strings.ToLower(msg.String()) {
	case "y", "enter":
		if err := m.store.SetDone(m.targetTask.ID, true); err != nil {
			m.statusMsg = fmt.Sprintf("Failed to mark done: %v", err)
			m.mode = modeList
			return m, nil
		}
		_ = m.reload()
		m.mode = modeAskDeleteAfterDone
		return m, nil
	case "n", "esc":
		m.mode = modeList
		m.statusMsg = "Cancelled."
		return m, nil
	}
	return m, nil
}

func (m Model) updateAskDeleteAfterDone(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch strings.ToLower(msg.String()) {
	case "y":
		if err := m.store.DeleteTask(m.targetTask.ID); err != nil {
			m.statusMsg = fmt.Sprintf("Failed to delete task: %v", err)
		} else {
			m.statusMsg = fmt.Sprintf("Completed task %q deleted.", m.targetTask.Title)
		}
		m.mode = modeList
		_ = m.reload()
		return m, nil
	case "n", "esc", "enter":
		m.statusMsg = fmt.Sprintf("Task %q marked done and kept.", m.targetTask.Title)
		m.mode = modeList
		_ = m.reload()
		if m.overStorageLimit && !m.storageWarned {
			m.mode = modeStorageWarning
			m.storageWarned = true
		}
		return m, nil
	}
	return m, nil
}

func (m Model) updateConfirmDelete(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch strings.ToLower(msg.String()) {
	case "y":
		if err := m.store.DeleteTask(m.targetTask.ID); err != nil {
			m.statusMsg = fmt.Sprintf("Failed to delete task: %v", err)
		} else {
			m.statusMsg = fmt.Sprintf("Deleted task %q.", m.targetTask.Title)
		}
		m.mode = modeList
		_ = m.reload()
		return m, nil
	case "n", "esc", "enter":
		m.mode = modeList
		m.statusMsg = "Delete cancelled."
		return m, nil
	}
	return m, nil
}

func (m Model) updateStorageWarning(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch strings.ToLower(msg.String()) {
	case "y":
		deleted, newSize, err := m.store.PruneUntilUnderLimit()
		if err != nil {
			m.statusMsg = fmt.Sprintf("Prune failed: %v", err)
		} else {
			m.statusMsg = fmt.Sprintf("Pruned %d old task(s) & ran VACUUM. DB size is now %s.", deleted, FormatBytes(newSize))
		}
		m.mode = modeList
		_ = m.reload()
		if !m.overStorageLimit {
			m.storageWarned = false
		}
		return m, nil
	case "n", "esc":
		m.mode = modeList
		m.statusMsg = "Storage prune skipped for now. Press 'p' anytime to prune."
		return m, nil
	}
	return m, nil
}

// ParseReminderTime parses user-entered reminder strings into local time.
// Supported formats:
//   - "YYYY-MM-DD HH:MM" or "YYYY-MM-DD HH:MM:SS"
//   - "YYYY-MM-DDTHH:MM"
//   - "HH:MM" (today, or tomorrow if already past)
//   - "+15m", "+2h", "+1h30m" (relative Go duration)
func ParseReminderTime(input string, now time.Time) (time.Time, error) {
	s := strings.TrimSpace(input)
	if s == "" {
		return time.Time{}, fmt.Errorf("empty reminder time")
	}

	if strings.HasPrefix(s, "+") {
		d, err := time.ParseDuration(s[1:])
		if err != nil || d <= 0 {
			return time.Time{}, fmt.Errorf("invalid relative duration %q (example: +15m, +2h)", s)
		}
		return now.Add(d), nil
	}

	layouts := []string{
		"2006-01-02 15:04:05",
		"2006-01-02 15:04",
		"2006-01-02T15:04:05",
		"2006-01-02T15:04",
	}
	for _, layout := range layouts {
		if t, err := time.ParseInLocation(layout, s, now.Location()); err == nil {
			return t, nil
		}
	}

	// Time-only HH:MM (today, or tomorrow if already passed)
	if tod, err := time.ParseInLocation("15:04", s, now.Location()); err == nil {
		candidate := time.Date(now.Year(), now.Month(), now.Day(), tod.Hour(), tod.Minute(), 0, 0, now.Location())
		if !candidate.After(now) {
			candidate = candidate.Add(24 * time.Hour)
		}
		return candidate, nil
	}

	return time.Time{}, fmt.Errorf("invalid reminder format %q (use YYYY-MM-DD HH:MM, HH:MM, or +15m)", s)
}

// FormatBytes formats a byte count as B, KB, or MB.
func FormatBytes(b int64) string {
	const (
		kb = 1024.0
		mb = 1024.0 * 1024.0
	)
	switch {
	case float64(b) >= mb:
		return fmt.Sprintf("%.2f MB", float64(b)/mb)
	case float64(b) >= kb:
		return fmt.Sprintf("%.1f KB", float64(b)/kb)
	default:
		return fmt.Sprintf("%d B", b)
	}
}

var (
	styleHeader = lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color("229")).
			Background(lipgloss.Color("57")).
			Padding(0, 1)

	styleMeta = lipgloss.NewStyle().
			Foreground(lipgloss.Color("245"))

	styleStorageWarn = lipgloss.NewStyle().
				Bold(true).
				Foreground(lipgloss.Color("196"))

	styleAlarmBanner = lipgloss.NewStyle().
				Bold(true).
				Foreground(lipgloss.Color("231")).
				Background(lipgloss.Color("196")).
				Padding(0, 1)

	styleSelected = lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color("86"))

	styleDone = lipgloss.NewStyle().
			Strikethrough(true).
			Foreground(lipgloss.Color("241"))

	styleReminder = lipgloss.NewStyle().
			Foreground(lipgloss.Color("214"))

	styleReminderFired = lipgloss.NewStyle().
				Foreground(lipgloss.Color("242"))

	styleModal = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(lipgloss.Color("63")).
			Padding(1, 2)

	styleWarnModal = lipgloss.NewStyle().
			Border(lipgloss.DoubleBorder()).
			BorderForeground(lipgloss.Color("196")).
			Padding(1, 2)

	styleHelp = lipgloss.NewStyle().
			Foreground(lipgloss.Color("244"))

	styleStatus = lipgloss.NewStyle().
			Foreground(lipgloss.Color("114"))

	styleErr = lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color("196"))
)

// View renders the current TUI screen.
func (m Model) View() string {
	var b strings.Builder

	pendingCount, doneCount := 0, 0
	for _, t := range m.tasks {
		if t.Done {
			doneCount++
		} else {
			pendingCount++
		}
	}

	storageStr := fmt.Sprintf("DB: %s / %s", FormatBytes(m.dbSizeBytes), FormatBytes(m.store.MaxSizeBytes))
	if m.overStorageLimit {
		storageStr = styleStorageWarn.Render("WARNING " + storageStr + " (EXCEEDED!)")
	} else {
		storageStr = styleMeta.Render(storageStr)
	}

	header := styleHeader.Render("go-todo") + "  " +
		styleMeta.Render(fmt.Sprintf("Pending: %d  Done: %d  Filter: %s", pendingCount, doneCount, m.filter)) +
		"  " + storageStr
	b.WriteString(header + "\n\n")

	if m.alarmBanner != "" {
		b.WriteString(styleAlarmBanner.Render(m.alarmBanner+"  (press 'c' to dismiss)") + "\n\n")
	}

	switch m.mode {
	case modeAdd, modeEdit:
		b.WriteString(m.renderForm())
	case modeConfirmDone:
		b.WriteString(styleModal.Render(fmt.Sprintf(
			"Mark task as done?\n\n  %s\n\n[y / Enter] Confirm Done    [n / Esc] Cancel",
			m.targetTask.Title,
		)))
	case modeAskDeleteAfterDone:
		b.WriteString(styleModal.Render(fmt.Sprintf(
			"Task marked as done!\n\n  %s\n\nDo you want to delete this task now?\n\n[y] Yes, delete it    [n / Enter] No, keep it",
			m.targetTask.Title,
		)))
	case modeConfirmDelete:
		b.WriteString(styleModal.Render(fmt.Sprintf(
			"Delete task permanently?\n\n  %s\n\n[y] Yes, delete    [n / Esc] Cancel",
			m.targetTask.Title,
		)))
	case modeStorageWarning:
		b.WriteString(styleWarnModal.Render(fmt.Sprintf(
			"SQLite Storage Warning\n\nCurrent database size: %s (limit: %s)\nOldest data will be deleted to bring storage back under the limit.\n\nPrune oldest completed tasks (falling back to oldest tasks) and VACUUM now?\n\n[y] Prune & VACUUM    [n / Esc] Skip for now",
			FormatBytes(m.dbSizeBytes),
			FormatBytes(m.store.MaxSizeBytes),
		)))
	default:
		b.WriteString(m.renderTaskList())
	}

	b.WriteString("\n\n")
	if m.statusMsg != "" {
		b.WriteString(styleStatus.Render(m.statusMsg) + "\n")
	}
	if m.mode == modeList {
		b.WriteString(styleHelp.Render("j/k: move • a: add • e: edit • space/enter: done • d: delete • f: filter • t: test alarm • p: prune DB • q: quit"))
	}
	return b.String()
}

func (m Model) renderTaskList() string {
	vis := m.visibleTasks()
	if len(vis) == 0 {
		return styleMeta.Render("No tasks here. Press 'a' to add a new task.")
	}

	var b strings.Builder
	now := time.Now()
	for i, t := range vis {
		cursor := "  "
		if i == m.cursor {
			cursor = "> "
		}
		check := "[ ]"
		if t.Done {
			check = "[x]"
		}

		title := t.Title
		if t.Done {
			title = styleDone.Render(title)
		} else if i == m.cursor {
			title = styleSelected.Render(title)
		}

		line := fmt.Sprintf("%s%s %s", cursor, check, title)

		if t.RemindAt != nil {
			remStr := t.RemindAt.Local().Format("2006-01-02 15:04")
			if t.Done || t.ReminderFired {
				line += "  " + styleReminderFired.Render("[reminded "+remStr+"]")
			} else if t.RemindAt.Before(now) {
				line += "  " + styleStorageWarn.Render("[DUE "+remStr+"]")
			} else {
				line += "  " + styleReminder.Render("[alarm "+remStr+"]")
			}
		}

		b.WriteString(line + "\n")
		if t.Notes != "" && i == m.cursor {
			b.WriteString("      " + styleMeta.Render(t.Notes) + "\n")
		}
	}
	return strings.TrimRight(b.String(), "\n")
}

func (m Model) renderForm() string {
	heading := "Add New Task"
	if m.mode == modeEdit {
		heading = "Edit Task"
	}
	labels := []string{"Title", "Notes", "Reminder"}
	var b strings.Builder
	b.WriteString(lipgloss.NewStyle().Bold(true).Render(heading) + "\n\n")
	for i, inp := range m.inputs {
		prefix := "  "
		if i == m.focusIndex {
			prefix = "> "
		}
		b.WriteString(fmt.Sprintf("%s%s:\n  %s\n\n", prefix, labels[i], inp.View()))
	}
	if m.formErr != "" {
		b.WriteString(styleErr.Render(m.formErr) + "\n\n")
	}
	b.WriteString(styleHelp.Render("Tab/Shift+Tab: switch field • Enter/Ctrl+S: save • Esc: cancel"))
	return styleModal.Render(b.String())
}
