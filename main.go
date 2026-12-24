package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"go-todo/internal/audio"
	"go-todo/internal/db"
	"go-todo/internal/reminder"
	"go-todo/internal/systemd"
	"go-todo/internal/tui"
)

func main() {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "check-reminders":
			runCheckReminders(os.Args[2:])
			return
		case "test-alarm":
			runTestAlarm(os.Args[2:])
			return
		case "install-systemd":
			runInstallSystemd(os.Args[2:])
			return
		case "uninstall-systemd":
			runUninstallSystemd()
			return
		case "status":
			runStatus(os.Args[2:])
			return
		case "help", "-h", "--help":
			printUsage()
			return
		}
	}

	fs := flag.NewFlagSet("go-todo", flag.ExitOnError)
	dbPath := fs.String("db", "", "Path to SQLite database (default: ~/.local/share/go-todo/todos.db)")
	_ = fs.Parse(os.Args[1:])

	store, err := db.Open(*dbPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error opening database: %v\n", err)
		os.Exit(1)
	}
	defer store.Close()

	p := tea.NewProgram(tui.NewModel(store), tea.WithAltScreen())
	if _, err := p.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "error running TUI: %v\n", err)
		os.Exit(1)
	}
}

func runCheckReminders(args []string) {
	fs := flag.NewFlagSet("check-reminders", flag.ExitOnError)
	dbPath := fs.String("db", "", "Path to SQLite database")
	silent := fs.Bool("silent", false, "Do not play audio alarm")
	_ = fs.Parse(args)

	store, err := db.Open(*dbPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error opening database: %v\n", err)
		os.Exit(1)
	}
	defer store.Close()

	fired, err := reminder.CheckAndFire(store, time.Now(), !*silent)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error checking reminders: %v\n", err)
		os.Exit(1)
	}
	for _, t := range fired {
		fmt.Printf("REMINDER FIRED: [%d] %s\n", t.ID, t.Title)
	}
}

func runTestAlarm(args []string) {
	fs := flag.NewFlagSet("test-alarm", flag.ExitOnError)
	freq := fs.Float64("freq", 0, "Play a single sine-wave frequency in Hz (0 = default multi-tone alarm)")
	dur := fs.Duration("duration", 600*time.Millisecond, "Duration for single-frequency tone")
	_ = fs.Parse(args)

	var err error
	if *freq > 0 {
		fmt.Printf("Playing %.1f Hz sine wave for %s...\n", *freq, *dur)
		err = audio.PlayFrequency(*freq, *dur)
	} else {
		fmt.Println("Playing default sine-wave alarm sequence...")
		err = audio.PlayAlarm()
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "alarm playback failed: %v\n", err)
		os.Exit(1)
	}
}

func runInstallSystemd(args []string) {
	fs := flag.NewFlagSet("install-systemd", flag.ExitOnError)
	dbPath := fs.String("db", "", "Path to SQLite database (optional; defaults to ~/.local/share/go-todo/todos.db)")
	binPath := fs.String("bin", "", "Path to go-todo binary (optional; defaults to current executable)")
	_ = fs.Parse(args)

	execPath := *binPath
	if execPath == "" {
		exe, err := os.Executable()
		if err != nil {
			fmt.Fprintf(os.Stderr, "failed to resolve executable path: %v\n", err)
			os.Exit(1)
		}
		execPath, err = filepath.EvalSymlinks(exe)
		if err != nil {
			execPath = exe
		}
	}

	svcPath, tmrPath, err := systemd.Install(execPath, *dbPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "systemd install error: %v\n", err)
		if svcPath != "" {
			fmt.Fprintf(os.Stderr, "Unit files written to:\n  %s\n  %s\n", svcPath, tmrPath)
			fmt.Fprintf(os.Stderr, "You can enable manually with:\n  systemctl --user daemon-reload && systemctl --user enable --now %s\n", systemd.TimerName)
		}
		os.Exit(1)
	}
	fmt.Printf("Installed and enabled systemd user timer:\n  Service: %s\n  Timer:   %s\n", svcPath, tmrPath)
}

func runUninstallSystemd() {
	if err := systemd.Uninstall(); err != nil {
		fmt.Fprintf(os.Stderr, "systemd uninstall error: %v\n", err)
		os.Exit(1)
	}
	fmt.Println("Disabled and removed go-todo systemd user service and timer.")
}

func runStatus(args []string) {
	fs := flag.NewFlagSet("status", flag.ExitOnError)
	dbPath := fs.String("db", "", "Path to SQLite database")
	_ = fs.Parse(args)

	store, err := db.Open(*dbPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error opening database: %v\n", err)
		os.Exit(1)
	}
	defer store.Close()

	tasks, err := store.ListTasks()
	if err != nil {
		fmt.Fprintf(os.Stderr, "error listing tasks: %v\n", err)
		os.Exit(1)
	}
	over, size, err := store.IsOverStorageLimit()
	if err != nil {
		fmt.Fprintf(os.Stderr, "error checking db size: %v\n", err)
		os.Exit(1)
	}

	pending, done, upcoming := 0, 0, 0
	for _, t := range tasks {
		if t.Done {
			done++
		} else {
			pending++
			if t.RemindAt != nil && !t.ReminderFired {
				upcoming++
			}
		}
	}

	fmt.Printf("Database:  %s\n", store.Path())
	fmt.Printf("Size:      %s / %s", tui.FormatBytes(size), tui.FormatBytes(store.MaxSizeBytes))
	if over {
		fmt.Print("  [WARNING: EXCEEDS 3MB LIMIT]")
	}
	fmt.Println()
	fmt.Printf("Tasks:     %d total (%d pending, %d done, %d active reminders)\n", len(tasks), pending, done, upcoming)
}

func printUsage() {
	fmt.Print(`go-todo - Terminal Todo & Reminder Application

Usage:
  go-todo [--db PATH]                        Launch interactive TUI
  go-todo check-reminders [--db PATH]        Check due reminders and play alarm
  go-todo test-alarm [--freq HZ]             Play sine-wave alarm sound
  go-todo install-systemd [--db PATH]        Install & enable systemd user .service/.timer
  go-todo uninstall-systemd                  Disable & remove systemd user units
  go-todo status [--db PATH]                 Show DB size and task summary
`)
}
