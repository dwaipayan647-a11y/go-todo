#!/usr/bin/env bash
set -euo pipefail

# Friendly automated installer for go-todo (targets Fedora and Debian/Ubuntu)

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
INSTALL_DIR="${HOME}/.local/bin"
BIN_PATH="${INSTALL_DIR}/go-todo"
AUTO_YES=false

if [[ "${1:-}" == "-y" || "${1:-}" == "--yes" ]]; then
    AUTO_YES=true
fi

# Colors (disabled if stdout is not a terminal)
if [[ -t 1 ]]; then
    BOLD="\033[1m"
    GREEN="\033[0;32m"
    YELLOW="\033[0;33m"
    RED="\033[0;31m"
    CYAN="\033[0;36m"
    RESET="\033[0m"
else
    BOLD="" GREEN="" YELLOW="" RED="" CYAN="" RESET=""
fi

info()    { printf "${CYAN}==>${RESET} %s\n" "$*"; }
success() { printf "${GREEN}✔${RESET} %s\n" "$*"; }
warn()    { printf "${YELLOW}!${RESET} %s\n" "$*"; }
err()     { printf "${RED}✖${RESET} %s\n" "$*" >&2; }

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
        printf "${BOLD}%s %s:${RESET} " "$prompt" "$hint"
        read -r reply || reply=""
        reply="${reply:-$default}"
        case "${reply,,}" in
            y|yes) return 0 ;;
            n|no)  return 1 ;;
            *)     echo "Please answer yes (y) or no (n)." ;;
        esac
    done
}

detect_distro() {
    DISTRO="unknown"

    if [[ -r /etc/os-release ]]; then
        # shellcheck disable=SC1091
        . /etc/os-release
        local id_lower="${ID:-}"
        local like_lower="${ID_LIKE:-}"
        id_lower="${id_lower,,}"
        like_lower="${like_lower,,}"

        if [[ "$id_lower" == "fedora" || "$like_lower" == *"fedora"* || "$like_lower" == *"rhel"* ]]; then
            DISTRO="fedora"
        elif [[ "$id_lower" == "debian" || "$id_lower" == "ubuntu" || "$like_lower" == *"debian"* || "$like_lower" == *"ubuntu"* ]]; then
            DISTRO="debian"
        fi
    fi
}

install_system_packages() {
    local need_go="$1"
    local need_notify="$2"
    local pkgs=()

    if [[ "$DISTRO" == "fedora" ]]; then
        [[ "$need_go" == true ]] && pkgs+=("golang")
        [[ "$need_notify" == true ]] && pkgs+=("libnotify")
        if (( ${#pkgs[@]} > 0 )); then
            info "Installing packages on Fedora (${pkgs[*]})..."
            sudo dnf install -y "${pkgs[@]}"
        fi
    elif [[ "$DISTRO" == "debian" ]]; then
        [[ "$need_go" == true ]] && pkgs+=("golang-go")
        [[ "$need_notify" == true ]] && pkgs+=("libnotify-bin")
        if (( ${#pkgs[@]} > 0 )); then
            info "Installing packages on Debian/Ubuntu (${pkgs[*]})..."
            sudo apt-get update
            sudo apt-get install -y "${pkgs[@]}"
        fi
    else
        warn "Could not automatically install packages for this Linux distribution."
        if [[ "$need_go" == true ]]; then
            err "Please install Go (https://go.dev/dl/) and run ./setup.sh again."
            exit 1
        fi
    fi
}

# go-todo's dependencies need a recent Go. Go 1.21+ downloads the exact version
# it needs by itself; older Go (e.g. Debian 12) gets the official Go instead.
ensure_modern_go() {
    local minor
    minor="$(go env GOVERSION | sed -E 's/^go1\.([0-9]+).*/\1/')"
    if [[ "$minor" =~ ^[0-9]+$ ]] && (( minor >= 21 )); then
        return 0
    fi

    warn "Your Go version is too old. Downloading the official Go (needs internet)..."
    local arch
    case "$(uname -m)" in
        x86_64)  arch="amd64" ;;
        aarch64) arch="arm64" ;;
        *) err "Unsupported CPU. Please install Go 1.26+ from https://go.dev/dl/"; exit 1 ;;
    esac
    local ver="go1.26.0"
    local sdk="${HOME}/.local/go-sdk"
    mkdir -p "$sdk"
    curl -fsSL "https://go.dev/dl/${ver}.linux-${arch}.tar.gz" | tar -xz -C "$sdk" --strip-components=1
    export PATH="${sdk}/bin:${PATH}"
    success "Installed Go to ${sdk}"
}

ensure_path() {
    if [[ ":${PATH}:" == *":${INSTALL_DIR}:"* ]]; then
        return 0
    fi

    echo
    if ask_yes_no "Add go-todo to your terminal so you can launch it from anywhere?" "Y"; then
        local export_line="export PATH=\"\$HOME/.local/bin:\$PATH\""
        local updated=false

        for rc in "${HOME}/.bashrc" "${HOME}/.zshrc"; do
            if [[ -f "$rc" ]]; then
                if ! grep -Fq '.local/bin' "$rc"; then
                    printf "\n# Added by go-todo setup\n%s\n" "$export_line" >> "$rc"
                    success "Updated $(basename "$rc")"
                    updated=true
                fi
            fi
        done

        if [[ "$updated" == false ]]; then
            printf "\n# Added by go-todo setup\n%s\n" "$export_line" >> "${HOME}/.bashrc"
            success "Added ~/.local/bin to ~/.bashrc"
        fi

        export PATH="${INSTALL_DIR}:${PATH}"
        warn "Open a new terminal (or run 'source ~/.bashrc') for the 'go-todo' shortcut to take effect everywhere."
    fi
}

main() {
    printf '\n%b=== go-todo Setup ===%b\n' "$BOLD" "$RESET"
    echo "This script will set up your Todo & Reminder app automatically."
    echo

    detect_distro
    case "$DISTRO" in
        fedora) info "Detected Fedora-based system." ;;
        debian) info "Detected Debian/Ubuntu-based system." ;;
        *)      warn "Unrecognized Linux distribution (this script is tailored for Fedora and Debian/Ubuntu)." ;;
    esac

    # 1. Check required & helpful tools
    local need_go=false
    local need_notify=false
    command -v go >/dev/null 2>&1 || need_go=true
    command -v notify-send >/dev/null 2>&1 || need_notify=true

    if [[ "$need_go" == true || "$need_notify" == true ]]; then
        echo
        if [[ "$need_go" == true && "$need_notify" == true ]]; then
            echo "To build the app and show pop-up notifications, we need to install Go and desktop notifications."
        elif [[ "$need_go" == true ]]; then
            echo "Go is required to build the app."
        else
            echo "Desktop notifications (notify-send) are not installed yet (optional, recommended for reminders)."
        fi

        if ask_yes_no "Install missing components automatically (may ask for your password)?" "Y"; then
            install_system_packages "$need_go" "$need_notify"
            success "Components installed."
        elif [[ "$need_go" == true ]]; then
            err "Go is required to build go-todo. Setup cancelled."
            exit 1
        else
            warn "Skipping desktop notifications; sound reminders will still work."
        fi
    else
        success "All required tools are already installed."
    fi

    ensure_modern_go

    # 2. Build and install binary
    echo
    info "Building go-todo..."
    mkdir -p "$INSTALL_DIR"
    (
        cd "$SCRIPT_DIR"
        go build -o "$BIN_PATH" .
    )
    chmod +x "$BIN_PATH"
    success "Installed go-todo to ${BIN_PATH}"

    # 3. Ensure ~/.local/bin is in PATH
    ensure_path

    # 4. Background reminders (systemd user timer)
    echo
    if ask_yes_no "Turn on background reminders so alarms ring even when the app is closed?" "Y"; then
        if "$BIN_PATH" install-systemd; then
            success "Background reminder timer is active!"
        else
            warn "Could not enable the background timer automatically."
            echo "You can try enabling it later with: ${BIN_PATH} install-systemd"
        fi
    else
        info "Skipped background reminders. Reminders will still ring while the app is open."
    fi

    # 5. Optional sound test
    echo
    if ask_yes_no "Would you like to test the reminder alarm sound now?" "N"; then
        info "Playing alarm sound..."
        "$BIN_PATH" test-alarm || warn "Could not play audio right now (check your speaker/volume settings)."
    fi

    # Done!
    printf '\n%b%bSetup complete!%b\n' "$GREEN" "$BOLD" "$RESET"
    echo "Start your todo app anytime by running:"
    echo "  go-todo"
    echo
    echo "Helpful shortcuts inside the app:"
    echo "  a = add task   e = edit   Space = mark done   d = delete   q = quit"
    echo
}

main "$@"
