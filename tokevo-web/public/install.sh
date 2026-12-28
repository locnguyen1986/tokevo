#!/usr/bin/env bash

set -euo pipefail

RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
BLUE='\033[0;34m'
CYAN='\033[0;36m'
NC='\033[0m'
BOLD='\033[1m'

log_info()    { echo -e "${BLUE}i${NC} $1"; }
log_success() { echo -e "${GREEN}✓${NC} $1"; }
log_warning() { echo -e "${YELLOW}!${NC} $1"; }
log_detail()  { [[ -n "${TOKEVO_DEBUG:-}" ]] && echo -e "    $1"; return 0; }
log_error()   { echo -e "${RED}✗${NC} $1"; }

print_banner() {
    echo ""
    echo -e "${BOLD}tokevo${NC}"
    echo ""
}

detect_releases_url() {
    if [[ -n "${TOKEVO_RELEASES_URL:-}" ]]; then
        echo "${TOKEVO_RELEASES_URL%/}"
        return
    fi
    echo "https://github.com/locnguyen1986/tokevo/releases/latest/download" # TOKEVO_INSTALLER_DEFAULT_URL
}

detect_platform() {
    local os arch
    os="$(uname -s | tr '[:upper:]' '[:lower:]')"
    arch="$(uname -m)"

    case "$os" in
        linux)  os="linux" ;;
        darwin) os="darwin" ;;
        *)
            log_error "Unsupported OS: $os" >&2
            echo "  Supported: linux, darwin (macOS)" >&2
            echo "  For Windows, use install.ps1 instead." >&2
            exit 1
            ;;
    esac

    case "$arch" in
        x86_64|amd64)   arch="x64" ;;
        aarch64|arm64)   arch="arm64" ;;
        *)
            log_error "Unsupported architecture: $arch" >&2
            echo "  Supported: x64 (x86_64), arm64 (aarch64)" >&2
            exit 1
            ;;
    esac

    echo "${os}-${arch}"
}

file_sha256() {
    if command -v sha256sum >/dev/null 2>&1; then
        sha256sum "$1" | awk '{print $1}'
    elif command -v shasum >/dev/null 2>&1; then
        shasum -a 256 "$1" | awk '{print $1}'
    elif command -v openssl >/dev/null 2>&1; then
        openssl dgst -sha256 "$1" | awk '{print $NF}'
    elif command -v python3 >/dev/null 2>&1; then
        python3 -c 'import hashlib,sys; print(hashlib.sha256(open(sys.argv[1],"rb").read()).hexdigest())' "$1"
    else
        echo ""
    fi
}

manifest_sha256() {
    echo "$1" \
        | grep -o "\"sha256_${2}\": *\"[0-9a-fA-F]\{64\}\"" \
        | grep -o '[0-9a-fA-F]\{64\}' | head -n1 || true
}

verify_download() {
    local file="$1" manifest="$2" binary_name="$3" releases_url="${4:-}"
    local expected actual
    expected=$(manifest_sha256 "$manifest" "$binary_name")

    if [[ -z "$expected" ]]; then
        log_error "The manifest publishes no checksum for ${binary_name}."
        rm -f "$file"
        exit 1
    fi

    actual=$(file_sha256 "$file")
    if [[ -z "$actual" ]]; then
        log_error "Cannot verify the download: no SHA-256 tool found."
        echo "  Install one of: coreutils (sha256sum), perl (shasum), openssl, or python3."
        echo "  Or download and verify manually:"
        echo "    curl -fsSL ${releases_url}/manifest.json"
        rm -f "$file"
        exit 1
    fi

    if [[ "$(echo "$actual" | tr 'A-F' 'a-f')" != "$(echo "$expected" | tr 'A-F' 'a-f')" ]]; then
        log_error "Downloaded binary failed checksum verification."
        echo "  expected sha256 ${expected}"
        echo "  got      sha256 ${actual}"
        rm -f "$file"
        exit 1
    fi
    log_detail "sha256 ${actual}"
    log_success "Downloaded and verified"
}

prepare_macos_binary() {
    local binary_path="$1"

    xattr -c "$binary_path" 2>/dev/null || true
    codesign --remove-signature "$binary_path" >/dev/null 2>&1 || true

    if ! codesign --force --sign - "$binary_path" >/dev/null 2>&1; then
        log_error "Failed to codesign the macOS CLI binary."
        echo "  The downloaded Tokevo CLI could not be prepared for execution on macOS."
        exit 1
    fi
}

install_binary() {
    local releases_url="$1"
    local platform="$2"
    local cli_name="${3:-tokevo}"

    local manifest_url="${releases_url}/manifest.json"
    local binary_name="${cli_name}-${platform}"

    log_detail "Downloading ${binary_name} from ${releases_url}"

    local manifest
    manifest=$(curl -fsSL "$manifest_url" 2>/dev/null) || {
        log_error "Failed to download the release manifest from ${manifest_url}"
        exit 1
    }

    if echo "$manifest" | grep -qi '<!DOCTYPE\|<html'; then
        log_error "Release manifest not found (got HTML). The release source may not publish CLI binaries yet."
        exit 1
    fi

    if [[ -z "$(manifest_sha256 "$manifest" "$binary_name")" ]]; then
        log_error "No CLI binary available for platform: ${platform}"
        exit 1
    fi

    local binary_url="${releases_url}/${binary_name}"
    local tmp
    tmp=$(mktemp)

    curl -fsSL "$binary_url" -o "$tmp" || {
        log_error "Failed to download ${binary_url}"
        rm -f "$tmp"
        exit 1
    }

    verify_download "$tmp" "$manifest" "$binary_name" "$releases_url"

    chmod +x "$tmp"

    if [[ "$(uname -s)" == "Darwin" ]]; then
        prepare_macos_binary "$tmp"
    fi

    local install_dir
    if [[ "$(id -u)" == "0" ]]; then
        install_dir="/usr/local/bin"
    else
        install_dir="${HOME}/.local/bin"
    fi

    mkdir -p "$install_dir"
    local install_path="${install_dir}/${cli_name}"

    if mv "$tmp" "$install_path" 2>/dev/null; then
        chmod +x "$install_path"
        log_success "Installed ${cli_name} (${install_path})"
    else
        rm -f "$tmp"
        log_error "Failed to install to ${install_path}"
        exit 1
    fi

    if [[ ":$PATH:" != *":${install_dir}:"* ]]; then
        export PATH="${install_dir}:$PATH"
        local shell_profile
        if [[ -n "${ZSH_VERSION:-}" ]] || [[ "$SHELL" == *"zsh"* ]]; then
            shell_profile="${HOME}/.zshrc"
        else
            shell_profile="${HOME}/.bashrc"
        fi
        if [[ -f "$shell_profile" ]] && ! grep -q "${install_dir}" "$shell_profile" 2>/dev/null; then
            echo "export PATH=\"${install_dir}:\$PATH\"" >> "$shell_profile"
            log_info "Added ${install_dir} to PATH in ${shell_profile}"
        fi
        log_warning "Open a new terminal, or run this, before using '${cli_name}' here:"
        echo "    export PATH=\"${install_dir}:\$PATH\""
    fi
}

main() {
    print_banner

    local releases_url_override=""
    local api_url_override="" # TOKEVO_INSTALLER_DEFAULT_API_URL
    local command_name="${TOKEVO_CLI_COMMAND:-}"
    while [[ $# -gt 0 ]]; do
        case $1 in
            --releases-url)   releases_url_override="${2:-}"; shift $(( $# > 1 ? 2 : 1 )) ;;
            --api-url)        api_url_override="${2:-}"; shift $(( $# > 1 ? 2 : 1 )) ;;
            --command-name)   command_name="${2:-}"; shift $(( $# > 1 ? 2 : 1 )) ;;
            *)                shift ;;
        esac
    done

    local releases_url
    if [[ -n "$releases_url_override" ]]; then
        releases_url="${releases_url_override%/}"
    else
        releases_url=$(detect_releases_url)
    fi

    local cli_name="tokevo"
    local label=""
    local default_band="" # TOKEVO_INSTALLER_DEFAULT_BAND
    case "${TOKEVO_BAND:-$default_band}" in
        dev|development)  cli_name="tokevo-dev";  label=" (development)" ;;
        stag|staging|stg) cli_name="tokevo-stag"; label=" (staging)" ;;
    esac
    log_detail "Release source: ${releases_url}"
    log_info "Installing Tokevo${label}..."

    local platform
    platform=$(detect_platform)
    install_binary "$releases_url" "$platform" "$cli_name"

    if [[ -n "$command_name" && "$command_name" != "$cli_name" ]]; then
        "$cli_name" alias "$command_name" </dev/null || log_warning "Use '${cli_name}' instead of '${command_name}'."
    fi

    echo ""

    if [[ "${TOKEVO_SKIP_AUTH:-}" == "1" ]]; then
        echo -e "${GREEN}${BOLD}Installed.${NC} Run '${cli_name} auth' to sign in."
        echo ""
        return 0
    fi

    log_info "Signing in..."
    echo ""

    local auth_args=()
    if [[ -n "$api_url_override" ]]; then
        auth_args+=(--api-url "$api_url_override")
    fi

    "$cli_name" auth ${auth_args[@]+"${auth_args[@]}"} </dev/tty

    echo ""
    echo -e "${GREEN}${BOLD}Setup complete!${NC}"
    echo ""
}

main "$@"
