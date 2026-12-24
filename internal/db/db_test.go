package db

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func openTestStore(t *testing.T) *Store {
	t.Helper()
	path := filepath.Join(t.TempDir(), "test.db")
	s, err := Open(path)
	if err != nil {
		t.Fatalf("Open(%q) failed: %v", path, err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func TestCRUDAndReminders(t *testing.T) {
	s := openTestStore(t)

	past := time.Now().Add(-2 * time.Minute)
	future := time.Now().Add(2 * time.Hour)

	t1, err := s.AddTask("Take medicine", "With water", &past)
	if err != nil {
		t.Fatalf("AddTask t1: %v", err)
	}
	t2, err := s.AddTask("Submit report", "", &future)
	if err != nil {
		t.Fatalf("AddTask t2: %v", err)
	}

	tasks, err := s.ListTasks()
	if err != nil || len(tasks) != 2 {
		t.Fatalf("ListTasks got %d tasks, err=%v", len(tasks), err)
	}

	// Only t1 should be due now.
	due, err := s.DueReminders(time.Now())
	if err != nil {
		t.Fatalf("DueReminders: %v", err)
	}
	if len(due) != 1 || due[0].ID != t1.ID {
		t.Fatalf("expected only t1 due, got %+v", due)
	}

	// Mark fired; should no longer be due.
	if ok, err := s.MarkReminderFired(t1.ID); err != nil || !ok {
		t.Fatalf("MarkReminderFired: ok=%v err=%v", ok, err)
	}
	if ok, _ := s.MarkReminderFired(t1.ID); ok {
		t.Fatalf("second claim of the same reminder should fail")
	}
	due, err = s.DueReminders(time.Now())
	if err != nil || len(due) != 0 {
		t.Fatalf("expected 0 due after firing, got %d (err=%v)", len(due), err)
	}

	// Updating reminder time should reset reminder_fired.
	newPast := time.Now().Add(-1 * time.Minute)
	if err := s.UpdateTask(t1.ID, "Take medicine (updated)", "After lunch", &newPast); err != nil {
		t.Fatalf("UpdateTask: %v", err)
	}
	due, err = s.DueReminders(time.Now())
	if err != nil || len(due) != 1 || due[0].Title != "Take medicine (updated)" {
		t.Fatalf("expected updated reminder to be due again, got %+v (err=%v)", due, err)
	}

	// Mark done & delete
	if err := s.SetDone(t2.ID, true); err != nil {
		t.Fatalf("SetDone: %v", err)
	}
	if err := s.DeleteTask(t2.ID); err != nil {
		t.Fatalf("DeleteTask: %v", err)
	}
	tasks, err = s.ListTasks()
	if err != nil || len(tasks) != 1 {
		t.Fatalf("expected 1 task after delete, got %d (err=%v)", len(tasks), err)
	}
}

func TestStorageLimitAndPruningOrder(t *testing.T) {
	s := openTestStore(t)

	// Add 10 completed tasks with large notes and 5 pending tasks.
	bigNote := strings.Repeat("A", 16*1024) // 16 KB each
	for i := 0; i < 10; i++ {
		task, err := s.AddTask("Done task", bigNote, nil)
		if err != nil {
			t.Fatalf("AddTask done %d: %v", i, err)
		}
		if err := s.SetDone(task.ID, true); err != nil {
			t.Fatalf("SetDone %d: %v", i, err)
		}
	}
	for i := 0; i < 5; i++ {
		if _, err := s.AddTask("Pending task", "small", nil); err != nil {
			t.Fatalf("AddTask pending %d: %v", i, err)
		}
	}

	// Set a small limit (64 KB) to trigger pruning without creating a 3MB file in unit tests.
	s.MaxSizeBytes = 64 * 1024

	over, size, err := s.IsOverStorageLimit()
	if err != nil {
		t.Fatalf("IsOverStorageLimit: %v", err)
	}
	if !over {
		t.Fatalf("expected DB (%d bytes) to exceed test limit (%d bytes)", size, s.MaxSizeBytes)
	}

	deleted, newSize, err := s.PruneUntilUnderLimit()
	if err != nil {
		t.Fatalf("PruneUntilUnderLimit: %v", err)
	}
	if deleted == 0 {
		t.Fatalf("expected tasks to be pruned")
	}
	if newSize > s.MaxSizeBytes {
		t.Fatalf("expected newSize (%d) <= limit (%d)", newSize, s.MaxSizeBytes)
	}

	// All 5 pending tasks should still remain because completed tasks are pruned first.
	remaining, err := s.ListTasks()
	if err != nil {
		t.Fatalf("ListTasks: %v", err)
	}
	pendingLeft := 0
	for _, tk := range remaining {
		if !tk.Done {
			pendingLeft++
		}
	}
	if pendingLeft != 5 {
		t.Fatalf("expected all 5 pending tasks preserved, got %d", pendingLeft)
	}
}
