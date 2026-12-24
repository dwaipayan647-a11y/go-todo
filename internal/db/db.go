package db

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"
)

const (
	// DefaultMaxSizeBytes is the 3 MiB SQLite storage warning threshold.
	DefaultMaxSizeBytes int64 = 3 * 1024 * 1024
)

// Task represents a single todo item stored in SQLite.
type Task struct {
	ID            int64
	Title         string
	Notes         string
	Done          bool
	RemindAt      *time.Time
	ReminderFired bool
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// Store wraps SQLite persistence for tasks and storage quota management.
type Store struct {
	db           *sql.DB
	path         string
	MaxSizeBytes int64
}

// DefaultDBPath returns ~/.local/share/go-todo/todos.db (respecting XDG_DATA_HOME).
func DefaultDBPath() (string, error) {
	if xdg := os.Getenv("XDG_DATA_HOME"); xdg != "" {
		return filepath.Join(xdg, "go-todo", "todos.db"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve user home dir: %w", err)
	}
	return filepath.Join(home, ".local", "share", "go-todo", "todos.db"), nil
}

// Open opens (or creates) the SQLite database at path and runs migrations.
func Open(path string) (*Store, error) {
	if path == "" {
		var err error
		path, err = DefaultDBPath()
		if err != nil {
			return nil, err
		}
	}

	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("create db directory %q: %w", dir, err)
	}

	sqlDB, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("open sqlite %q: %w", path, err)
	}

	// Single writer connection avoids lock contention inside the process.
	sqlDB.SetMaxOpenConns(1)

	pragmas := []string{
		"PRAGMA busy_timeout = 5000;",
		"PRAGMA journal_mode = WAL;",
		"PRAGMA foreign_keys = ON;",
	}
	for _, p := range pragmas {
		if _, err := sqlDB.Exec(p); err != nil {
			sqlDB.Close()
			return nil, fmt.Errorf("exec pragma %q: %w", p, err)
		}
	}

	s := &Store{
		db:           sqlDB,
		path:         path,
		MaxSizeBytes: DefaultMaxSizeBytes,
	}
	if err := s.migrate(); err != nil {
		sqlDB.Close()
		return nil, err
	}
	return s, nil
}

// Path returns the filesystem path of the SQLite database.
func (s *Store) Path() string {
	return s.path
}

// Close closes the underlying SQLite connection.
func (s *Store) Close() error {
	if s.db == nil {
		return nil
	}
	return s.db.Close()
}

func (s *Store) migrate() error {
	const schema = `
CREATE TABLE IF NOT EXISTS tasks (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	title TEXT NOT NULL,
	notes TEXT NOT NULL DEFAULT '',
	done INTEGER NOT NULL DEFAULT 0,
	remind_at TEXT,
	reminder_fired INTEGER NOT NULL DEFAULT 0,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_tasks_remind_at ON tasks(remind_at) WHERE remind_at IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_tasks_done_updated ON tasks(done, updated_at);
`
	if _, err := s.db.Exec(schema); err != nil {
		return fmt.Errorf("migrate schema: %w", err)
	}
	return nil
}

// ListTasks returns all tasks ordered by pending first, then upcoming reminder, then newest.
func (s *Store) ListTasks() ([]Task, error) {
	const query = `
SELECT id, title, notes, done, remind_at, reminder_fired, created_at, updated_at
FROM tasks
ORDER BY
	done ASC,
	CASE WHEN remind_at IS NULL THEN 1 ELSE 0 END ASC,
	remind_at ASC,
	id DESC;
`
	rows, err := s.db.Query(query)
	if err != nil {
		return nil, fmt.Errorf("list tasks: %w", err)
	}
	defer rows.Close()

	var tasks []Task
	for rows.Next() {
		t, err := scanTask(rows)
		if err != nil {
			return nil, err
		}
		tasks = append(tasks, t)
	}
	return tasks, rows.Err()
}

// AddTask inserts a new task and returns it.
func (s *Store) AddTask(title, notes string, remindAt *time.Time) (Task, error) {
	if title == "" {
		return Task{}, errors.New("task title cannot be empty")
	}
	now := time.Now().UTC()
	var remindStr sql.NullString
	if remindAt != nil {
		remindStr = sql.NullString{String: remindAt.UTC().Format(time.RFC3339), Valid: true}
	}

	res, err := s.db.Exec(
		`INSERT INTO tasks (title, notes, done, remind_at, reminder_fired, created_at, updated_at)
		 VALUES (?, ?, 0, ?, 0, ?, ?)`,
		title, notes, remindStr, now.Format(time.RFC3339), now.Format(time.RFC3339),
	)
	if err != nil {
		return Task{}, fmt.Errorf("insert task: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return Task{}, fmt.Errorf("last insert id: %w", err)
	}
	var remindCopy *time.Time
	if remindAt != nil {
		rt := remindAt.Local()
		remindCopy = &rt
	}
	return Task{
		ID:        id,
		Title:     title,
		Notes:     notes,
		Done:      false,
		RemindAt:  remindCopy,
		CreatedAt: now.Local(),
		UpdatedAt: now.Local(),
	}, nil
}

// UpdateTask updates title, notes, and reminder time of an existing task.
// If the reminder time changes, reminder_fired is reset to false.
func (s *Store) UpdateTask(id int64, title, notes string, remindAt *time.Time) error {
	if title == "" {
		return errors.New("task title cannot be empty")
	}

	var prevRemind sql.NullString
	var prevFired int
	if err := s.db.QueryRow(`SELECT remind_at, reminder_fired FROM tasks WHERE id = ?`, id).Scan(&prevRemind, &prevFired); err != nil {
		return fmt.Errorf("lookup task %d: %w", id, err)
	}

	var newRemind sql.NullString
	if remindAt != nil {
		newRemind = sql.NullString{String: remindAt.UTC().Format(time.RFC3339), Valid: true}
	}

	fired := prevFired
	if prevRemind != newRemind {
		fired = 0
	}

	now := time.Now().UTC().Format(time.RFC3339)
	_, err := s.db.Exec(
		`UPDATE tasks SET title = ?, notes = ?, remind_at = ?, reminder_fired = ?, updated_at = ? WHERE id = ?`,
		title, notes, newRemind, fired, now, id,
	)
	if err != nil {
		return fmt.Errorf("update task %d: %w", id, err)
	}
	return nil
}

// SetDone marks a task done or pending.
func (s *Store) SetDone(id int64, done bool) error {
	doneInt := 0
	if done {
		doneInt = 1
	}
	now := time.Now().UTC().Format(time.RFC3339)
	_, err := s.db.Exec(`UPDATE tasks SET done = ?, updated_at = ? WHERE id = ?`, doneInt, now, id)
	if err != nil {
		return fmt.Errorf("set done task %d: %w", id, err)
	}
	return nil
}

// DeleteTask deletes a task by ID.
func (s *Store) DeleteTask(id int64) error {
	_, err := s.db.Exec(`DELETE FROM tasks WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("delete task %d: %w", id, err)
	}
	return nil
}

// DueReminders returns all incomplete tasks whose reminder is <= now and not yet fired.
func (s *Store) DueReminders(now time.Time) ([]Task, error) {
	const query = `
SELECT id, title, notes, done, remind_at, reminder_fired, created_at, updated_at
FROM tasks
WHERE done = 0
  AND remind_at IS NOT NULL
  AND reminder_fired = 0
  AND remind_at <= ?
ORDER BY remind_at ASC;
`
	rows, err := s.db.Query(query, now.UTC().Format(time.RFC3339))
	if err != nil {
		return nil, fmt.Errorf("query due reminders: %w", err)
	}
	defer rows.Close()

	var tasks []Task
	for rows.Next() {
		t, err := scanTask(rows)
		if err != nil {
			return nil, err
		}
		tasks = append(tasks, t)
	}
	return tasks, rows.Err()
}

// MarkReminderFired claims a task's reminder so it only rings once.
// It returns true only for the caller that actually claimed it, which prevents
// the TUI and the systemd timer from both ringing for the same reminder.
func (s *Store) MarkReminderFired(id int64) (bool, error) {
	now := time.Now().UTC().Format(time.RFC3339)
	res, err := s.db.Exec(`UPDATE tasks SET reminder_fired = 1, updated_at = ? WHERE id = ? AND reminder_fired = 0`, now, id)
	if err != nil {
		return false, fmt.Errorf("mark reminder fired %d: %w", id, err)
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// StorageSizeBytes returns the total on-disk bytes used by the SQLite database
// (main file + WAL + SHM files).
func (s *Store) StorageSizeBytes() (int64, error) {
	var total int64
	for _, suffix := range []string{"", "-wal", "-shm"} {
		info, err := os.Stat(s.path + suffix)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return 0, fmt.Errorf("stat %s: %w", s.path+suffix, err)
		}
		total += info.Size()
	}
	return total, nil
}

// IsOverStorageLimit reports whether the database size exceeds MaxSizeBytes.
func (s *Store) IsOverStorageLimit() (bool, int64, error) {
	size, err := s.StorageSizeBytes()
	if err != nil {
		return false, 0, err
	}
	return size > s.MaxSizeBytes, size, nil
}

// Vacuum runs VACUUM and truncates the WAL to reclaim disk space.
func (s *Store) Vacuum() error {
	if _, err := s.db.Exec(`VACUUM;`); err != nil {
		return fmt.Errorf("vacuum: %w", err)
	}
	if _, err := s.db.Exec(`PRAGMA wal_checkpoint(TRUNCATE);`); err != nil {
		return fmt.Errorf("wal checkpoint: %w", err)
	}
	return nil
}

// PruneOldest deletes up to count tasks (oldest completed first, then oldest overall)
// and vacuums the database. Returns the number of deleted tasks.
func (s *Store) PruneOldest(count int) (int64, error) {
	if count <= 0 {
		return 0, nil
	}
	res, err := s.db.Exec(`
DELETE FROM tasks
WHERE id IN (
	SELECT id FROM tasks
	ORDER BY done DESC, updated_at ASC, created_at ASC, id ASC
	LIMIT ?
);`, count)
	if err != nil {
		return 0, fmt.Errorf("prune oldest tasks: %w", err)
	}
	deleted, _ := res.RowsAffected()
	if err := s.Vacuum(); err != nil {
		return deleted, err
	}
	return deleted, nil
}

// PruneUntilUnderLimit deletes oldest completed tasks (falling back to oldest tasks)
// in batches and runs VACUUM until the database is under MaxSizeBytes or empty.
func (s *Store) PruneUntilUnderLimit() (deleted int64, newSize int64, err error) {
	// First try reclaiming free space without deleting anything.
	if err = s.Vacuum(); err != nil {
		return 0, 0, err
	}
	over, size, err := s.IsOverStorageLimit()
	if err != nil || !over {
		return 0, size, err
	}

	for over {
		var totalTasks int
		if err = s.db.QueryRow(`SELECT COUNT(*) FROM tasks`).Scan(&totalTasks); err != nil {
			return deleted, size, fmt.Errorf("count tasks: %w", err)
		}
		if totalTasks == 0 {
			break
		}
		batch := totalTasks / 5
		if batch < 5 {
			batch = 5
		}
		if batch > totalTasks {
			batch = totalTasks
		}
		n, err := s.PruneOldest(batch)
		if err != nil {
			return deleted, size, err
		}
		deleted += n
		if n == 0 {
			break
		}
		over, size, err = s.IsOverStorageLimit()
		if err != nil {
			return deleted, size, err
		}
	}
	return deleted, size, nil
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanTask(r rowScanner) (Task, error) {
	var (
		t         Task
		doneInt   int
		firedInt  int
		remindStr sql.NullString
		created   string
		updated   string
	)
	if err := r.Scan(&t.ID, &t.Title, &t.Notes, &doneInt, &remindStr, &firedInt, &created, &updated); err != nil {
		return Task{}, fmt.Errorf("scan task: %w", err)
	}
	t.Done = doneInt != 0
	t.ReminderFired = firedInt != 0

	if remindStr.Valid && remindStr.String != "" {
		parsed, err := time.Parse(time.RFC3339, remindStr.String)
		if err == nil {
			local := parsed.Local()
			t.RemindAt = &local
		}
	}
	if parsed, err := time.Parse(time.RFC3339, created); err == nil {
		t.CreatedAt = parsed.Local()
	}
	if parsed, err := time.Parse(time.RFC3339, updated); err == nil {
		t.UpdatedAt = parsed.Local()
	}
	return t, nil
}
