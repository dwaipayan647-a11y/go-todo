# go-todo

A terminal (TUI) Todo and Alarm Reminder application written in Go using Bubble Tea, SQLite, pure-Go sine-wave audio synthesis, and Linux `systemd` user timers.

## Features

- **Task management (TUI)**: Add, edit, delete, filter (`All` / `Pending` / `Done`), and complete tasks.
- **Done confirmation + delete prompt**: Marking a task done asks for confirmation first, then immediately asks whether you want to delete or keep the completed task.
- **Date & time alarm reminders**: Set optional reminders (`YYYY-MM-DD HH:MM`, `HH:MM`, or relative `+15m`, `+2h`). When due, plays a pure-Go multi-frequency sine-wave alarm (300Hz / 400Hz / 450Hz) and sends a desktop notification if `notify-send` is installed.
- **Background Linux `systemd` `.service` & `.timer`**: Fires alarms every minute even when the TUI is closed, plus in-TUI alarm checks when open.
- **3 MB SQLite storage limit warning & pruning**: Monitors total SQLite storage (including WAL/SHM). When it exceeds **3 MB**, warns you in the TUI that old data will be deleted and prompts to prune oldest completed tasks (falling back to oldest tasks) and run `VACUUM`.

## Quick Setup (Fedora & Debian/Ubuntu)

Run the interactive setup script to install any missing tools, build `go-todo`, add it to your `PATH`, and enable background reminders:

```bash
./setup.sh
```

For a non-interactive install using all recommended defaults:

```bash
./setup.sh --yes
```

To uninstall `go-todo` (removes the binary, disables background reminders, cleans up any `PATH` line added by `setup.sh`, and optionally deletes your saved tasks):

```bash
./uninstall.sh
```

## Pre-built Binary (GitHub Releases)

Download `go-todo-linux-amd64` (or `go-todo-linux-arm64`) from the [Releases](https://github.com/dwaipayan647-a11y/go-todo/releases) page:

```bash
mkdir -p ~/.local/bin
mv go-todo-linux-amd64 ~/.local/bin/go-todo
chmod +x ~/.local/bin/go-todo
```

To publish a new release (built and uploaded automatically by `.github/workflows/release.yml`):

```bash
git tag v0.1.0
git push origin v0.1.0
```

## Manual Build

```bash
go build -o go-todo .
```

Optional: install into `~/.local/bin`:

```bash
mkdir -p ~/.local/bin
cp go-todo ~/.local/bin/go-todo
```

## Usage

```bash
# Launch the interactive TUI (default DB: ~/.local/share/go-todo/todos.db)
./go-todo

# Use a custom SQLite database path
./go-todo --db /path/to/todos.db

# Test the sine-wave alarm sound
./go-todo test-alarm
./go-todo test-alarm --freq 300 --duration 800ms

# Check database size and task counts
./go-todo status

# Manually run the reminder check once
./go-todo check-reminders
```

## TUI Keybindings

| Key | Action |
| --- | --- |
| `j` / `k` or `↑` / `↓` | Move selection |
| `a` or `n` | Add a new task |
| `e` | Edit selected task |
| `Space` or `Enter` | Mark task done (confirms, then asks whether to delete) / unmark done |
| `d` or `x` | Delete selected task |
| `f` | Cycle filter (`All` → `Pending` → `Done`) |
| `t` | Play test sine-wave alarm |
| `p` | Open DB storage prune & `VACUUM` prompt |
| `c` or `Esc` | Dismiss alarm banner / cancel modal |
| `q` or `Ctrl+C` | Quit |

## Systemd User Service & Timer (Linux)

To automatically check reminders and play the alarm every minute in the background:

```bash
./go-todo install-systemd
```

This writes and enables:
- `~/.config/systemd/user/go-todo-reminder.service`
- `~/.config/systemd/user/go-todo-reminder.timer`

To verify or disable:

```bash
systemctl --user status go-todo-reminder.timer
./go-todo uninstall-systemd
```

Reference unit templates are also included in `systemd/go-todo-reminder.service` and `systemd/go-todo-reminder.timer`.

## Compatibility & Tested Environment

- **Tested:** Ubuntu 26.04.1 LTS toolbox container running on Fedora 45.
- **Not tested:** Windows and macOS (background reminder timers rely on Linux `systemd` user units, so Windows/macOS are currently unsupported/untested).

