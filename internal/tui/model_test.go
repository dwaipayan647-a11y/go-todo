package tui

import (
	"path/filepath"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"go-todo/internal/db"
)

func TestParseReminderTime(t *testing.T) {
	loc := time.Local
	now := time.Date(2026, 12, 24, 14, 0, 0, 0, loc)

	got, err := ParseReminderTime("2026-12-25 09:30", now)
	if err != nil {
		t.Fatalf("full date:time failed: %v", err)
	}
	if got.Year() != 2026 || got.Month() != 12 || got.Day() != 25 || got.Hour() != 9 || got.Minute() != 30 {
		t.Fatalf("unexpected parsed time: %v", got)
	}

	// Future HH:MM today
	got, err = ParseReminderTime("15:30", now)
	if err != nil || got.Day() != 24 || got.Hour() != 15 || got.Minute() != 30 {
		t.Fatalf("unexpected today HH:MM: %v, err=%v", got, err)
	}

	// Past HH:MM rolls over to tomorrow
	got, err = ParseReminderTime("10:00", now)
	if err != nil || got.Day() != 25 || got.Hour() != 10 || got.Minute() != 0 {
		t.Fatalf("expected rollover to day 25, got %v, err=%v", got, err)
	}

	// Relative duration
	got, err = ParseReminderTime("+15m", now)
	if err != nil || !got.Equal(now.Add(15*time.Minute)) {
		t.Fatalf("unexpected relative time: %v, err=%v", got, err)
	}

	if _, err := ParseReminderTime("not-a-time", now); err == nil {
		t.Fatalf("expected error for invalid reminder")
	}
}

func TestDoneConfirmAndAskDeleteFlow(t *testing.T) {
	store, err := db.Open(filepath.Join(t.TempDir(), "tui.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer store.Close()

	_, _ = store.AddTask("Task A", "", nil)
	_, _ = store.AddTask("Task B", "", nil)

	m := NewModel(store)

	// Press space on first task -> should enter modeConfirmDone
	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{' '}})
	m = updated.(Model)
	if m.mode != modeConfirmDone {
		t.Fatalf("expected modeConfirmDone, got %v", m.mode)
	}

	// Confirm done with 'y' -> should mark done and enter modeAskDeleteAfterDone
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'y'}})
	m = updated.(Model)
	if m.mode != modeAskDeleteAfterDone {
		t.Fatalf("expected modeAskDeleteAfterDone, got %v", m.mode)
	}

	// Answer 'y' to delete -> task should be deleted and return to modeList
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'y'}})
	m = updated.(Model)
	if m.mode != modeList {
		t.Fatalf("expected modeList, got %v", m.mode)
	}
	if len(m.tasks) != 1 {
		t.Fatalf("expected 1 task remaining after delete, got %d", len(m.tasks))
	}

	// Repeat for remaining task, but answer 'n' to keep it
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = updated.(Model)
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'y'}})
	m = updated.(Model)
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'n'}})
	m = updated.(Model)
	if m.mode != modeList || len(m.tasks) != 1 || !m.tasks[0].Done {
		t.Fatalf("expected remaining task marked done and kept, got mode=%v tasks=%+v", m.mode, m.tasks)
	}
}
