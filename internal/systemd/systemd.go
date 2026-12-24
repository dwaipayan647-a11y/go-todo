package systemd

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
)

const (
	ServiceName = "go-todo-reminder.service"
	TimerName   = "go-todo-reminder.timer"
)

// UserUnitDir returns ~/.config/systemd/user (respecting XDG_CONFIG_HOME).
func UserUnitDir() (string, error) {
	if xdg := os.Getenv("XDG_CONFIG_HOME"); xdg != "" {
		return filepath.Join(xdg, "systemd", "user"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve home dir: %w", err)
	}
	return filepath.Join(home, ".config", "systemd", "user"), nil
}

// RenderService generates the systemd user .service unit content.
func RenderService(execPath, dbPath string) string {
	execStart := fmt.Sprintf("%q check-reminders", execPath)
	if dbPath != "" {
		execStart = fmt.Sprintf("%q check-reminders --db %q", execPath, dbPath)
	}
	return fmt.Sprintf(`[Unit]
Description=go-todo Reminder Checker and Alarm
After=graphical-session.target sound.target

[Service]
Type=oneshot
ExecStart=%s
`, execStart)
}

// RenderTimer generates the systemd user .timer unit content.
// Runs every minute on the minute (and catches up missed reminders on wake/boot).
func RenderTimer() string {
	return `[Unit]
Description=Run go-todo reminder check every minute

[Timer]
OnCalendar=*-*-* *:*:00
AccuracySec=5s
Persistent=true
Unit=go-todo-reminder.service

[Install]
WantedBy=timers.target
`
}

// Install writes the .service and .timer files to ~/.config/systemd/user,
// reloads systemd user daemon, and enables + starts the timer.
func Install(execPath, dbPath string) (servicePath, timerPath string, err error) {
	unitDir, err := UserUnitDir()
	if err != nil {
		return "", "", err
	}
	if err := os.MkdirAll(unitDir, 0o755); err != nil {
		return "", "", fmt.Errorf("create systemd user dir %q: %w", unitDir, err)
	}

	servicePath = filepath.Join(unitDir, ServiceName)
	timerPath = filepath.Join(unitDir, TimerName)

	if err := os.WriteFile(servicePath, []byte(RenderService(execPath, dbPath)), 0o644); err != nil {
		return "", "", fmt.Errorf("write service file: %w", err)
	}
	if err := os.WriteFile(timerPath, []byte(RenderTimer()), 0o644); err != nil {
		return "", "", fmt.Errorf("write timer file: %w", err)
	}

	if out, err := exec.Command("systemctl", "--user", "daemon-reload").CombinedOutput(); err != nil {
		return servicePath, timerPath, fmt.Errorf("systemctl --user daemon-reload failed: %w (%s)", err, string(out))
	}
	if out, err := exec.Command("systemctl", "--user", "enable", "--now", TimerName).CombinedOutput(); err != nil {
		return servicePath, timerPath, fmt.Errorf("systemctl --user enable --now %s failed: %w (%s)", TimerName, err, string(out))
	}
	return servicePath, timerPath, nil
}

// Uninstall disables and stops the timer, removes unit files, and reloads systemd.
func Uninstall() error {
	unitDir, err := UserUnitDir()
	if err != nil {
		return err
	}
	_ = exec.Command("systemctl", "--user", "disable", "--now", TimerName).Run()
	_ = os.Remove(filepath.Join(unitDir, TimerName))
	_ = os.Remove(filepath.Join(unitDir, ServiceName))
	if out, err := exec.Command("systemctl", "--user", "daemon-reload").CombinedOutput(); err != nil {
		return fmt.Errorf("systemctl --user daemon-reload failed: %w (%s)", err, string(out))
	}
	return nil
}
