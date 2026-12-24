#!/usr/bin/env bash
set -euo pipefail

# Friendly uninstaller for go-todo

BIN_PATH="${HOME}/.local/bin/go-todo"
DATA_DIR="${XDG_DATA_HOME:-${HOME}/.local/share}/go-todo"
UNIT_DIR="${XDG_CONFIG_HOME:-${HOME}/.config}/systemd/user"
SERVICE_FILE="${UNIT_DIR}/go-todo-reminder.service"
TIMER_FILE="${UNIT_DIR}/go-todo-reminder.timer"

AUTO_YES=false
PURGE_DATA=false

for arg in "$@"; do
    case "$arg" in
        -y|--yes)   AUTO_YES=true ;;
        --purge)    PURGE_DATA=true ;;
        -h|--help)
            echo "Usage: ./uninstall.sh [--yes] [--purge]"
            echo "  --yes    Skip confirmation prompts (keeps your saved tasks unless --purge is also set)"
            echo "  --purge  Also delete your saved tasks database (${DATA_DIR})"
            exit 0
            ;;
        *)
            echo "Unknown option: $arg" >&2
            exit 1
            ;;
    esac
done

if [[ -t 1 ]]; then
    BOLD="\033[1m"
    GREEN="\033[0;32m"
    YELLOW="\033[0;33m"
    CYAN="\033[0;36m"
    RESET="\033[0m"
else
    BOLD="" GREEN="" YELLOW="" CYAN="" RESET=""
fi

info()    { printf '%b==>%b %s\n' "$CYAN" "$RESET" "$*"; }
success() { printf '%b✔%b %s\n' "$GREEN" "$RESET" "$*"; }
warn()    { printf '%b!%b %s\n' "$YELLOW" "$RESET" "$*"; }

ask_yes_no() {
    local prompt="$1"
    local default="$2" # Y or N
    if [[ "$AUTO_YES" == true ]]; then
        [[ "$default" == "Y" ]] && return 0 || return 1
    fi

    local hint="[Y/n]"
    [[ "$default" == "N" ]] && hint="[y/N]"

    local reply
    while true; do
        printf '%b%s %s:%b ' "$BOLD" "$prompt" "$hint" "$RESET"
        read -r reply || reply=""
        reply="${reply:-$default}"
        case "${reply,,}" in
            y|yes) return 0 ;;
            n|no)  return 1 ;;
            *)     echo "Please answer yes (y) or no (n)." ;;
        esac
    done
}

remove_systemd_units() {
    if [[ -f "$SERVICE_FILE" || -f "$TIMER_FILE" ]]; then
        info "Turning off background reminders..."
        if [[ -x "$BIN_PATH" ]]; then
            "$BIN_PATH" uninstall-systemd >/dev/null 2>&1 || true
        fi
        if command -v systemctl >/dev/null 2>&1; then
            systemctl --user disable --now go-todo-reminder.timer >/dev/null 2>&1 || true
        fi
        rm -f "$TIMER_FILE" "$SERVICE_FILE"
        if command -v systemctl >/dev/null 2>&1; then
            systemctl --user daemon-reload >/dev/null 2>&1 || true
        fi
        success "Background reminder service and timer removed."
    else
        info "No background reminder service found."
    fi
}

cleanup_shell_rc() {
    local marker="# Added by go-todo setup"
    for rc in "${HOME}/.bashrc" "${HOME}/.zshrc"; do
        if [[ -f "$rc" ]] && grep -Fq "$marker" "$rc"; then
            local tmp
            tmp="$(mktemp)"
            awk -v m="$marker" '
                $0 == m { skip=1; next }
                skip == 1 && $0 ~ /export PATH=.*\.local\/bin/ { skip=0; next }
                { skip=0; print }
            ' "$rc" > "$tmp"
            mv "$tmp" "$rc"
            success "Removed go-todo PATH entry from $(basename "$rc")."
        fi
    done
}

main() {
    printf '\n%b=== go-todo Uninstall ===%b\n\n' "$BOLD" "$RESET"

    if [[ "$AUTO_YES" == false ]]; then
        if ! ask_yes_no "Are you sure you want to uninstall go-todo?" "N"; then
            echo "Uninstall cancelled."
            exit 0
        fi
    fi

    echo
    # 1. Remove systemd background reminder units
    remove_systemd_units

    # 2. Remove binary
    if [[ -f "$BIN_PATH" ]]; then
        rm -f "$BIN_PATH"
        success "Removed app binary (${BIN_PATH})."
    else
        info "App binary was not found at ${BIN_PATH}."
    fi

    # 3. Clean up shell RC entry added by setup.sh
    cleanup_shell_rc

    # 4. Ask before deleting saved tasks database
    if [[ -d "$DATA_DIR" ]]; then
        echo
        if [[ "$PURGE_DATA" == true ]] || ask_yes_no "Also delete your saved tasks and database (${DATA_DIR})?" "N"; then
            rm -rf "$DATA_DIR"
            success "Deleted saved tasks data (${DATA_DIR})."
        else
            warn "Kept your saved tasks at ${DATA_DIR}."
        fi
    fi

    printf '\n%b%bgo-todo has been uninstalled.%b\n\n' "$GREEN" "$BOLD" "$RESET"
}

main "$@"
