package reminder

import (
	"fmt"
	"os/exec"
	"time"

	"go-todo/internal/audio"
	"go-todo/internal/db"
)

// CheckAndFire checks the database for due unnotified reminders at time now,
// marks them as fired, optionally sends a desktop notification, and plays the
// sine-wave alarm sound if playSound is true.
func CheckAndFire(store *db.Store, now time.Time, playSound bool) ([]db.Task, error) {
	due, err := store.DueReminders(now)
	if err != nil {
		return nil, err
	}
	if len(due) == 0 {
		return nil, nil
	}

	var claimed []db.Task
	for _, t := range due {
		ok, err := store.MarkReminderFired(t.ID)
		if err != nil {
			return claimed, fmt.Errorf("mark reminder fired for task %d: %w", t.ID, err)
		}
		if !ok {
			continue // another process already handled it
		}
		claimed = append(claimed, t)
		sendDesktopNotification(t)
	}
	if len(claimed) == 0 {
		return nil, nil
	}
	due = claimed

	if playSound {
		_ = audio.PlayAlarm()
	}

	return due, nil
}

func sendDesktopNotification(t db.Task) {
	bin, err := exec.LookPath("notify-send")
	if err != nil {
		return
	}
	body := t.Title
	if t.Notes != "" {
		body = fmt.Sprintf("%s\n%s", t.Title, t.Notes)
	}
	_ = exec.Command(bin, "-u", "normal", "-a", "go-todo", "Todo Reminder", body).Run()
}
