#!/bin/sh

# Color definitions for terminal output (disabled when stdout is not a terminal)
if [ -t 1 ]; then
    RED='\033[0;31m'
    GREEN='\033[0;32m'
    YELLOW='\033[0;33m'
    BLUE='\033[0;34m'
    PURPLE='\033[0;35m'
    CYAN='\033[0;36m'
    WHITE='\033[1;37m'
    DIM='\033[2m'
    NC='\033[0m' # No Color
    COLOR_ENABLED=1
else
    RED='' GREEN='' YELLOW='' BLUE='' PURPLE='' CYAN='' WHITE='' DIM='' NC=''
    COLOR_ENABLED=0
fi

# 详细日志写入临时文件，界面上默认不显示；失败退出时打印日志末尾便于排查。
INSTALL_LOG=$(mktemp 2>/dev/null) || INSTALL_LOG="/tmp/komari-agent-install.$$.log"
: > "$INSTALL_LOG"

DL_PID=""
on_exit() {
    status=$?
    if [ -n "$DL_PID" ]; then
        kill "$DL_PID" 2>/dev/null
        printf '\n'
    fi
    if [ "$status" -ne 0 ] && [ -s "$INSTALL_LOG" ]; then
        printf '\n%b\n' "  ${DIM}Last log lines (full log: $INSTALL_LOG):${NC}" >&2
        tail -n 15 "$INSTALL_LOG" | sed 's/^/    /' >&2
    else
        rm -f "$INSTALL_LOG"
    fi
}
trap on_exit EXIT
trap 'exit 130' INT TERM

# Logging functions: routine messages only go to the log file.
log_quiet() {
    printf '%b\n' "$1" | sed 's/\x1b\[[0-9;]*m//g' >> "$INSTALL_LOG"
}

log_info() {
    log_quiet "$1"
}

log_success() {
    log_quiet "[OK] $1"
}

log_step() {
    log_quiet "$1"
}

log_config() {
    log_quiet "[CONFIG] $1"
}

log_warning() {
    log_quiet "[WARNING] $1"
    printf '%b\n' "  ${YELLOW}!${NC} $1"
}

log_error() {
    log_quiet "[ERROR] $1"
    printf '%b\n' "  ${RED}✗ $1${NC}" >&2
}

# Hint shown to the user (e.g. how to recover from an error).
log_hint() {
    log_quiet "$1"
    printf '%b\n' "    ${DIM}$1${NC}"
}

# Visible progress line for each installation phase.
ui_step() {
    log_quiet "==> $1"
    printf '%b\n' "  ${CYAN}▸${NC} $1"
    # 预览模式放慢节奏，方便观察界面。
    [ "${install_preview:-false}" = true ] && sleep 1
}

# Run a command with its output captured in the log file.
quiet() {
    "$@" >> "$INSTALL_LOG" 2>&1
}

# ASCII banner, same as the server installer.
show_banner() {
    printf '%b' "$CYAN"
    cat <<'ASCII_ART'
<-.(`-')            <-. (`-')   (`-')  _    (`-')   _
 __( OO)      .->      \(OO )_  (OO ).-/ <-.(OO )  (_)
'-'. ,--.(`-')----. ,--./  ,-.) / ,---.  ,------,) ,-(`-')
|  .'   /( OO).-.  '|   `.'   | | \ /`.\ |   /`. ' | ( OO)
|      /)( _) | |  ||  |'.'|  | '-'|_.' ||  |_.' | |  |  )
|  .   '  \|  |)|  ||  |   |  |(|  .-.  ||  .   .'(|  |_/
|  |\   \  '  '-'  '|  |   |  | |  | |  ||  |\  \  |  |'->
    `--' '--'   `-----' `--'   `--' `--' `--'`--' '--' `--'
ASCII_ART
    printf '%b' "$NC"
    show_sponsor
}

# 赞助商横幅：KFCHOST 字符矩阵中用颜色拼出大字（awk 实现，兼容 POSIX sh）。
SPONSOR_URL='https://kfchost.com/center/routeflex?aff=AFF113234NWFB'
show_sponsor() {
    awk -v color="$COLOR_ENABLED" 'BEGIN {
        word = "KFCHOST"; cols = 59; pad = 2; rows = 7
        f["K"] = "##...##|##..##.|##.##..|####...|##.##..|##..##.|##...##"
        f["F"] = "#######|##.....|##.....|######.|##.....|##.....|##....."
        f["C"] = ".######|##.....|##.....|##.....|##.....|##.....|.######"
        f["H"] = "##...##|##...##|##...##|#######|##...##|##...##|##...##"
        f["O"] = ".#####.|##...##|##...##|##...##|##...##|##...##|.#####."
        f["S"] = ".######|##.....|##.....|.#####.|.....##|.....##|######."
        f["T"] = "#######|..###..|..###..|..###..|..###..|..###..|..###.."
        for (r = 1; r <= rows; r++) {
            mask = sprintf("%" pad "s", ""); gsub(/ /, "0", mask)
            for (i = 1; i <= length(word); i++) {
                split(f[substr(word, i, 1)], g, "|")
                seg = g[r]
                gsub(/#/, (i <= 3 ? "1" : "2"), seg)
                gsub(/\./, "0", seg)
                mask = mask seg "0"
            }
            while (length(mask) < cols) mask = mask "0"
            line = ""
            for (c = 1; c <= cols; c++) {
                ch = substr(word, ((r - 1) * cols + c - 1) % length(word) + 1, 1)
                if (color == 1) {
                    m = substr(mask, c, 1)
                    if (m == "1") esc = "\033[1;93m"
                    else if (m == "2") esc = "\033[1;97m"
                    else esc = "\033[0;32m"
                    line = line esc ch
                } else {
                    line = line ch
                }
            }
            printf "%s%s\n", line, (color == 1 ? "\033[0m" : "")
        }
    }'
    if [ "$COLOR_ENABLED" -eq 1 ]; then
        printf '%b%s%b\n' '\033[1;94m' 'KFCHost 超低价日本 VPS $0.99/月 · 日本 VPS 性价比 No.1' "$NC"
        printf '%b%s%b\n' '\033[1;96m' '含硬盘和 IP · 2TB 大流量 · 回国线路自由切' "$NC"
        printf '%b\033[4m%s%b\n' '\033[1;97m' "$SPONSOR_URL" "$NC"
    else
        printf '%s\n%s\n%s\n' 'KFCHost 超低价日本 VPS $0.99/月 · 日本 VPS 性价比 No.1' \
            '含硬盘和 IP · 2TB 大流量 · 回国线路自由切' "$SPONSOR_URL"
    fi
    printf '\n'
}

# $EUID 是 bash 专有变量, ash/dash 下未定义, 补 POSIX 回退
EUID=${EUID:-$(id -u)}

# Default values
service_name="komari-agent"
target_dir="/opt/komari"
github_proxy=""
install_version="" # New parameter for specifying version
install_dir_specified=false
install_no_mirror=false # 关闭自动加速镜像
service_user="${SUDO_USER:-$(id -un)}"
user_service=false
install_preview=false # 预览模式：只展示界面与下载进度，不改动系统

# Detect OS
os_type=$(uname -s)
case $os_type in
    Darwin)
        os_name="darwin"
        target_dir="/usr/local/komari"  # Use /usr/local on macOS
        # Check if we can write to /usr/local, fallback to user directory
        if [ ! -w "/usr/local" ] && [ "$EUID" -ne 0 ]; then
            target_dir="$HOME/.komari"
            log_info "No write permission to /usr/local, using user directory: $target_dir"
        fi
        ;;
    Linux)
        os_name="linux"
        ;;
    FreeBSD)
        os_name="freebsd"
        ;;
    MINGW*|MSYS*|CYGWIN*)
        os_name="windows"
        target_dir="/c/komari"  # Use C:\komari on Windows
        ;;
    *)
        log_error "Unsupported operating system: $os_type"
        exit 1
        ;;
esac

# Parse install-specific arguments
komari_args=""
# [[ ]] -> [ ] (POSIX)
while [ $# -gt 0 ]; do
    case $1 in
        --install-dir)
            target_dir="$2"
            install_dir_specified=true
            shift 2
            ;;
        --install-service-name)
            service_name="$2"
            shift 2
            ;;
        --install-ghproxy)
            github_proxy="$2"
            shift 2
            ;;
        --install-version)
            install_version="$2"
            shift 2
            ;;
        --install-no-mirror) # 新增: 关闭自动加速镜像
            install_no_mirror=true
            shift
            ;;
        --install-preview) # 预览安装界面, 下载到临时文件后删除, 不安装服务
            install_preview=true
            shift
            ;;
        --install*)
            log_warning "Unknown install parameter: $1"
            shift
            ;;
        *)
            # Non-install arguments go to komari_args
            komari_args="$komari_args $1"
            shift
            ;;
    esac
done

# Remove leading space from komari_args if present
komari_args="${komari_args# }"

# A direct, unprivileged installation belongs entirely to the invoking user.
if [ "$EUID" -ne 0 ] && [ "$install_dir_specified" = false ]; then
    case "$os_name" in
        linux|freebsd)
            target_dir="${XDG_DATA_HOME:-$HOME/.local/share}/komari"
            ;;
    esac
fi

komari_agent_path="${target_dir}/agent"
if [ "$install_preview" = true ]; then
    komari_agent_path=$(mktemp 2>/dev/null) || komari_agent_path="/tmp/komari-agent-preview.$$"
fi

# User services are the only service type a non-root Linux installation can manage.
if [ "$EUID" -ne 0 ] && [ "$os_name" = "linux" ] && [ "$install_preview" = false ]; then
    if command -v systemctl >/dev/null 2>&1 && systemctl --user show-environment >/dev/null 2>&1; then
        user_service=true
    else
        log_error "A non-root Linux installation requires a running systemd user session"
        log_hint "Log in through systemd or install with elevated privileges."
        exit 1
    fi
fi

show_banner
log_config "Installation configuration:"
log_config "  Service name: ${GREEN}$service_name${NC}"
log_config "  Service user: ${GREEN}$service_user${NC}"
log_config "  Install directory: ${GREEN}$target_dir${NC}"
log_config "  GitHub proxy: ${GREEN}${github_proxy:-(direct)}${NC}"
log_config "  Binary arguments: ${GREEN}$komari_args${NC}"
if [ -n "$install_version" ]; then
    log_config "  Specified agent version: ${GREEN}$install_version${NC}"
else
    log_config "  Agent version: ${GREEN}Latest${NC}"
fi

# Function to uninstall the previous installation
uninstall_previous() {
    log_step "Checking for previous installation..."
    
    # Stop and disable service if it exists
    if [ "$user_service" = true ]; then
        if systemctl --user list-unit-files | grep -q "${service_name}.service"; then
            log_info "Stopping and disabling existing systemd user service..."
            quiet systemctl --user stop "${service_name}.service" || true
            quiet systemctl --user disable "${service_name}.service" || true
            rm -f "${XDG_CONFIG_HOME:-$HOME/.config}/systemd/user/${service_name}.service"
            quiet systemctl --user daemon-reload
        fi
    elif command -v systemctl >/dev/null 2>&1 && systemctl list-unit-files | grep -q "${service_name}.service"; then
        log_info "Stopping and disabling existing systemd service..."
        quiet systemctl stop ${service_name}.service
        quiet systemctl disable ${service_name}.service
        rm -f "/etc/systemd/system/${service_name}.service"
        quiet systemctl daemon-reload
    elif command -v rc-service >/dev/null 2>&1 && [ -f "/etc/init.d/${service_name}" ]; then
        log_info "Stopping and disabling existing OpenRC service..."
        quiet rc-service ${service_name} stop
        quiet rc-update del ${service_name} default
        rm -f "/etc/init.d/${service_name}"
    elif command -v uci >/dev/null 2>&1 && [ -f "/etc/init.d/${service_name}" ]; then
        log_info "Stopping and disabling existing procd service..."
        quiet /etc/init.d/${service_name} stop
        quiet /etc/init.d/${service_name} disable
        rm -f "/etc/init.d/${service_name}"
    elif command -v initctl >/dev/null 2>&1 && [ -f "/etc/init/${service_name}.conf" ]; then
        log_info "Stopping and removing existing upstart service..."
        quiet initctl stop ${service_name}
        rm -f "/etc/init/${service_name}.conf"
    elif [ "$os_name" = "darwin" ] && command -v launchctl >/dev/null 2>&1; then
        # macOS launchd service - check both system and user locations
        system_plist="/Library/LaunchDaemons/com.komari.${service_name}.plist"
        user_plist="$HOME/Library/LaunchAgents/com.komari.${service_name}.plist"
        
        if [ -f "$system_plist" ]; then
            log_info "Stopping and removing existing system launchd service..."
            quiet launchctl bootout system "$system_plist" 2>/dev/null || true
            rm -f "$system_plist"
        fi
        
        if [ -f "$user_plist" ]; then
            log_info "Stopping and removing existing user launchd service..."
            quiet launchctl bootout gui/$(id -u) "$user_plist" 2>/dev/null || true
            rm -f "$user_plist"
        fi
    fi
    
    # Remove old binary if it exists
    if [ -f "$komari_agent_path" ]; then
        log_info "Removing old binary..."
        rm -f "$komari_agent_path"
    fi
}

# Uninstall previous installation
ui_step "Preparing environment"
[ "$install_preview" = true ] || uninstall_previous

install_dependencies() {
    log_step "Checking and installing dependencies..."

    local deps="curl"
    local missing_deps=""
    for cmd in $deps; do
        if ! command -v $cmd >/dev/null 2>&1; then
            missing_deps="$missing_deps $cmd"
        fi
    done

    if [ -n "$missing_deps" ]; then
        if [ "$EUID" -ne 0 ]; then
            log_error "Missing required dependencies:$missing_deps"
            log_hint "Install them with your system package manager, then run this script again."
            exit 1
        fi
        # Check package manager and install dependencies
        if command -v apt >/dev/null 2>&1; then
            log_info "Using apt to install dependencies..."
            quiet apt update
            quiet apt install -y $missing_deps
        elif command -v yum >/dev/null 2>&1; then
            log_info "Using yum to install dependencies..."
            quiet yum install -y $missing_deps
        elif command -v apk >/dev/null 2>&1; then
            log_info "Using apk to install dependencies..."
            quiet apk add $missing_deps
        elif command -v opkg >/dev/null 2>&1; then # OpenWrt / iStoreOS
            log_info "Using opkg to install dependencies (OpenWrt/iStoreOS)..."
            quiet opkg update
            quiet opkg install $missing_deps
        elif command -v brew >/dev/null 2>&1; then
            log_info "Using Homebrew to install dependencies..."
            quiet brew install $missing_deps
        else
            log_error "No supported package manager found (apt/yum/apk/opkg/brew)"
            exit 1
        fi
        
        # Verify installation
        for cmd in $missing_deps; do
            if ! command -v $cmd >/dev/null 2>&1; then
                log_error "Failed to install $cmd"
                exit 1
            fi
        done
        log_success "Dependencies installed successfully"
    else
        log_success "Dependencies already satisfied"
    fi
}

 
# Install dependencies
[ "$install_preview" = true ] || install_dependencies

 

# Architecture detection with platform-specific support
arch=$(uname -m)
case $arch in
    x86_64)
        arch="amd64"
        ;;
    aarch64|arm64)
        arch="arm64"
        ;;
    loongarch64|loong64)
        arch="loong64"
        ;;
    i386|i686)
        # x86 (32-bit) support
        case $os_name in
            freebsd|linux|windows)
                arch="386"
                ;;
            *)
                log_error "32-bit x86 architecture not supported on $os_name"
                exit 1
                ;;
        esac
        ;;
    armv7*|armv6*)
        # ARM 32-bit support
        case $os_name in
            freebsd|linux)
                arch="arm"
                ;;
            *)
                log_error "32-bit ARM architecture not supported on $os_name"
                exit 1
                ;;
        esac
        ;;
    *)
        log_error "Unsupported architecture: $arch on $os_name"
        exit 1
        ;;
esac
log_info "Detected OS: ${GREEN}$os_name${NC}, Architecture: ${GREEN}$arch${NC}"

file_name="komari-agent-${os_name}-${arch}"

resolve_snapshot_version() {
    snapshot_api_url="https://api.github.com/repos/komari-monitor/komari-agent/releases?per_page=100"
    if [ -n "$github_proxy" ]; then
        snapshot_api_urls="${github_proxy}/${snapshot_api_url} ${snapshot_api_url}"
    else
        snapshot_api_urls="$snapshot_api_url"
    fi

    for api_url in $snapshot_api_urls; do
        if ! releases_json=$(curl -fsSL --connect-timeout 15 \
            -H "Accept: application/vnd.github+json" \
            -H "User-Agent: komari-agent-installer" \
            "$api_url" 2>> "$INSTALL_LOG"); then
            releases_json=""
        fi

        if [ -n "$releases_json" ]; then
            RESOLVED_SNAPSHOT_VERSION=$(printf '%s\n' "$releases_json" |
                grep -o '"tag_name":[[:space:]]*"Snapshot-[^"]*"' |
                sed 's/.*"\(Snapshot-[^"]*\)".*/\1/' |
                LC_ALL=C sort -r |
                head -n 1)
            if [ -n "$RESOLVED_SNAPSHOT_VERSION" ]; then
                return 0
            fi
        fi

        if [ "$api_url" != "$snapshot_api_url" ]; then
            log_warning "Failed to resolve snapshot releases through GitHub proxy, retrying directly."
        fi
    done

    return 1
}

version_to_install="latest"
if [ -n "$install_version" ]; then
    if [ "$install_version" = "snapshot" ]; then
        log_info "Resolving the latest snapshot version..."
        if ! resolve_snapshot_version; then
            log_error "Failed to resolve the latest snapshot version."
            exit 1
        fi
        version_to_install="$RESOLVED_SNAPSHOT_VERSION"
        log_success "Latest snapshot version: ${GREEN}$version_to_install${NC}"
    else
        log_info "Attempting to install specified version: ${GREEN}$install_version${NC}"
        version_to_install="$install_version"
    fi
else
    log_info "No version specified, installing the latest version."
fi

# Construct download URL
if [ "$version_to_install" = "latest" ]; then
    download_path="latest/download"
else
    download_path="download/${version_to_install}"
fi

if [ -n "$github_proxy" ]; then
    # Use proxy for GitHub releases
    download_url="${github_proxy}/https://github.com/komari-monitor/komari-agent/releases/${download_path}/${file_name}"
else
    # Direct access to GitHub releases
    download_url="https://github.com/komari-monitor/komari-agent/releases/${download_path}/${file_name}"
fi

log_step "Creating installation directory: ${GREEN}$target_dir${NC}"
if [ "$install_preview" = false ]; then
    mkdir -p "$target_dir"
    if [ "$EUID" -eq 0 ] && [ "$service_user" != "root" ]; then
        chown "$service_user" "$target_dir"
    fi
fi

# Download with automatic mirror fallback.
# 直连失败自动依次尝试常见 GitHub 加速镜像, 可用 --install-no-mirror 关闭.
if [ -n "$github_proxy" ] || [ "$install_no_mirror" = "true" ]; then
    download_urls="$download_url"
else
    download_urls="
${download_url}
https://ghfast.top/${download_url}
https://gh-proxy.com/${download_url}
https://ghproxy.net/${download_url}
"
fi

# Format a byte count like docker: 512B / 12.3kB / 45.6MB.
fmt_bytes() {
    awk -v b="$1" 'BEGIN {
        if (b >= 1000000000) printf "%.2fGB", b / 1000000000
        else if (b >= 1000000) printf "%.2fMB", b / 1000000
        else if (b >= 1000) printf "%.1fkB", b / 1000
        else printf "%dB", b
    }'
}

# Render one docker-pull style status line: "<id>: <status> [====>   ]  x/y".
dl_render() {
    # $1=label $2=status $3=current $4=total $5=color
    dl_bar=""
    if [ -n "$4" ] && [ "$4" -gt 0 ] 2>/dev/null; then
        dl_bar=$(awk -v c="$3" -v t="$4" 'BEGIN {
            w = 50; n = int(c * w / t); if (n > w) n = w
            s = "["; for (i = 0; i < w; i++) s = s (i < n - 1 ? "=" : (i == n - 1 ? (n == w ? "=" : ">") : " "))
            printf "%s]", s
        }')
        dl_bar="${dl_bar}  $(fmt_bytes "$3")/$(fmt_bytes "$4")"
    elif [ -n "$3" ]; then
        dl_bar="$(fmt_bytes "$3")"
    fi
    printf '\r\033[K  %b%s:%b %b%s%b %s' "$WHITE" "$1" "$NC" "$5" "$2" "$NC" "$dl_bar"
}

# Download $1 to $2, drawing a docker-pull style progress line labelled $3.
download_with_progress() {
    dl_url="$1"; dl_out="$2"; dl_label="$3"
    # 预取文件大小（跟随重定向，取最后一个 Content-Length）。
    dl_total=$(curl -sIL --connect-timeout 15 "$dl_url" 2>/dev/null |
        tr -d '\r' | awk 'tolower($1) == "content-length:" { n = $2 } END { print n + 0 }')
    if [ ! -t 1 ]; then
        curl -fsSL --connect-timeout 15 -o "$dl_out" "$dl_url" 2>> "$INSTALL_LOG"
        return $?
    fi
    dl_render "$dl_label" "Waiting" "" "" "$DIM"
    : > "$dl_out"
    # 预览模式限速到约 800kB/s，让进度条走得慢一些。
    dl_rate=""
    [ "${install_preview:-false}" = true ] && dl_rate="--limit-rate 800k"
    # shellcheck disable=SC2086
    curl -fsSL $dl_rate --connect-timeout 15 -o "$dl_out" "$dl_url" 2>> "$INSTALL_LOG" &
    DL_PID=$!
    while kill -0 "$DL_PID" 2>/dev/null; do
        dl_cur=$(wc -c < "$dl_out" 2>/dev/null | tr -d ' ')
        if [ "${dl_cur:-0}" -gt 0 ]; then
            dl_render "$dl_label" "Downloading" "$dl_cur" "$dl_total" ""
        fi
        sleep 0.2 2>/dev/null || sleep 1
    done
    wait "$DL_PID"
    dl_rc=$?
    DL_PID=""
    if [ "$dl_rc" -eq 0 ] && [ -s "$dl_out" ]; then
        dl_render "$dl_label" "Download complete" "" "" "$GREEN"
        printf '\n'
    else
        dl_render "$dl_label" "Download failed" "" "" "$RED"
        printf '\n'
        [ "$dl_rc" -eq 0 ] && dl_rc=1
    fi
    return "$dl_rc"
}

dl_ok=""
dl_attempt=0
ui_step "Pulling ${file_name} (${version_to_install})"
for u in $download_urls; do
    dl_attempt=$((dl_attempt + 1))
    dl_host=$(printf '%s' "$u" | sed 's#^[a-z]*://##; s#/.*##')
    log_info "URL: $u"
    if download_with_progress "$u" "$komari_agent_path" "$dl_host"; then
        dl_ok=1
        break
    fi
    rm -f "$komari_agent_path"
done

if [ -z "$dl_ok" ]; then
    log_error "Download failed from all sources (direct + mirrors)"
    log_hint "Retry later, or specify --install-ghproxy <mirror-prefix> manually"
    exit 1
fi

# Set executable permissions
chmod +x "$komari_agent_path"
if [ "$EUID" -eq 0 ] && [ "$service_user" != "root" ]; then
    chown "$service_user" "$komari_agent_path"
fi
log_success "Komari-agent installed to ${GREEN}$komari_agent_path${NC}"

# Detect init system and configure service
ui_step "Configuring system service"

if [ "$install_preview" = true ]; then
    rm -f "$komari_agent_path"
    echo ""
    printf '%b\n' "  ${GREEN}✓${NC} ${WHITE}Komari Agent installed and running${NC} ${YELLOW}(preview, nothing changed)${NC}"
    printf '%b\n' "    ${DIM}Service:${NC} ${service_name}   ${DIM}Path:${NC} ${target_dir}/agent"
    echo ""
    exit 0
fi

# Function to detect actual init system
detect_init_system() {
    # Check if running on NixOS (special case)
    if [ -f /etc/NIXOS ]; then
        echo "nixos"
        return
    fi
    
    # Alpine Linux MUST be checked first
    # Alpine always uses OpenRC, even in containers where PID 1 might be different
    if [ -f /etc/alpine-release ]; then
        if command -v rc-service >/dev/null 2>&1 || [ -f /sbin/openrc-run ]; then
            echo "openrc"
            return
        fi
    fi
    
    # Get PID 1 process for other detection
    local pid1_process=$(ps -p 1 -o comm= 2>/dev/null | tr -d ' ')
    
    # If PID 1 is systemd, use systemd
    if [ "$pid1_process" = "systemd" ] || [ -d /run/systemd/system ]; then
        if command -v systemctl >/dev/null 2>&1; then
            # Additional verification that systemd is actually functioning
            if systemctl list-units >/dev/null 2>&1; then
                echo "systemd"
                return
            fi
        fi
    fi
    
    # Check for Gentoo OpenRC (PID 1 is openrc-init)
    if [ "$pid1_process" = "openrc-init" ]; then
        if command -v rc-service >/dev/null 2>&1; then
            echo "openrc"
            return
        fi
    fi
    
    # Check for other OpenRC systems (not Alpine, already handled)
    # Some systems use traditional init with OpenRC
    if [ "$pid1_process" = "init" ] && [ ! -f /etc/alpine-release ]; then
        # Check if OpenRC is actually managing services
        if [ -d /run/openrc ] && command -v rc-service >/dev/null 2>&1; then
            echo "openrc"
            return
        fi
        # Check for OpenRC files
        if [ -f /sbin/openrc ] && command -v rc-service >/dev/null 2>&1; then
            echo "openrc"
            return
        fi
    fi
    
    # Check for OpenWrt's procd
    if command -v uci >/dev/null 2>&1 && [ -f /etc/rc.common ]; then
        echo "procd"
        return
    fi
    
    # Check for macOS launchd
    if [ "$os_name" = "darwin" ] && command -v launchctl >/dev/null 2>&1; then
        echo "launchd"
        return
    fi
    
    # Fallback: if systemctl exists and appears functional, assume systemd
    if command -v systemctl >/dev/null 2>&1; then
        if systemctl list-units >/dev/null 2>&1; then
            echo "systemd"
            return
        fi
    fi
    
    # Last resort: check for OpenRC without other indicators
    if command -v rc-service >/dev/null 2>&1 && [ -d /etc/init.d ]; then
        echo "openrc"
        return
    fi

    # check for Upstart (CentOS 6)
    if command -v initctl >/dev/null 2>&1 && [ -d /etc/init ]; then
        echo "upstart"
        return
    fi
    
    echo "unknown"
}

init_system=$(detect_init_system)
if [ "$user_service" = true ]; then
    init_system="systemd-user"
fi
log_info "Detected init system: ${GREEN}$init_system${NC}"

# Handle each init system
if [ "$init_system" = "nixos" ]; then
    log_warning "NixOS detected. System services must be configured declaratively."
    log_hint "Please add the following to your NixOS configuration:"
    echo ""
    printf '%b\n' "${CYAN}systemd.services.${service_name} = {${NC}"
    printf '%b\n' "${CYAN}  description = \"Komari Agent Service\";${NC}"
    printf '%b\n' "${CYAN}  after = [ \"network.target\" ];${NC}"
    printf '%b\n' "${CYAN}  wantedBy = [ \"multi-user.target\" ];${NC}"
    printf '%b\n' "${CYAN}  serviceConfig = {${NC}"
    printf '%b\n' "${CYAN}    Type = \"simple\";${NC}"
    printf '%b\n' "${CYAN}    ExecStart = \"${komari_agent_path} ${komari_args}\";${NC}"
    printf '%b\n' "${CYAN}    WorkingDirectory = \"${target_dir}\";${NC}"
    printf '%b\n' "${CYAN}    Restart = \"always\";${NC}"
    printf '%b\n' "${CYAN}    User = \"${service_user}\";${NC}"
    printf '%b\n' "${CYAN}    environment = { GODEBUG = \"disablethp=1\"; };${NC}"
    printf '%b\n' "${CYAN}  };${NC}"
    printf '%b\n' "${CYAN}};${NC}"
    echo ""
    log_hint "Then run: sudo nixos-rebuild switch"
    log_warning "Service not started automatically on NixOS. Please rebuild your configuration."
elif [ "$init_system" = "openrc" ]; then
    # OpenRC service configuration
    log_info "Using OpenRC for service management"
    service_file="/etc/init.d/${service_name}"
    cat > "$service_file" << EOF
#!/sbin/openrc-run

name="Komari Agent Service"
description="Komari monitoring agent"
command="${komari_agent_path}"
command_args="${komari_args}"
command_user="${service_user}"
directory="${target_dir}"
pidfile="/run/${service_name}.pid"
retry="SIGTERM/30"
supervisor=supervise-daemon

depend() {
    need net
    after network
}
EOF

    # Set permissions and enable service
    chmod +x "$service_file"
    quiet rc-update add ${service_name} default
    if ! quiet rc-service ${service_name} start; then
        log_error "Failed to start OpenRC service ${service_name}"
        exit 1
    fi
    log_success "OpenRC service configured and started"
elif [ "$init_system" = "systemd-user" ]; then
    log_info "Using systemd user service management"
    service_dir="${XDG_CONFIG_HOME:-$HOME/.config}/systemd/user"
    service_file="${service_dir}/${service_name}.service"
    mkdir -p "$service_dir"
    cat > "$service_file" << EOF
[Unit]
Description=Komari Agent Service
After=network.target

[Service]
Type=simple
ExecStart=${komari_agent_path} ${komari_args}
WorkingDirectory=${target_dir}
Environment="GODEBUG=disablethp=1"
Restart=always

[Install]
WantedBy=default.target
EOF
    quiet systemctl --user daemon-reload
    if ! quiet systemctl --user enable --now "${service_name}.service"; then
        log_error "Failed to start systemd user service ${service_name}"
        log_hint "Check: journalctl --user -u ${service_name}"
        exit 1
    fi
    log_success "Systemd user service configured and started"
elif [ "$init_system" = "systemd" ]; then
    # Systemd service configuration
    log_info "Using systemd for service management"
    service_file="/etc/systemd/system/${service_name}.service"
    cat > "$service_file" << EOF
[Unit]
Description=Komari Agent Service
After=network.target

[Service]
Type=simple
ExecStart=${komari_agent_path} ${komari_args}
WorkingDirectory=${target_dir}
Environment="GODEBUG=disablethp=1"
Restart=always
User=${service_user}

[Install]
WantedBy=multi-user.target
EOF

    # Reload systemd and start service
    quiet systemctl daemon-reload
    quiet systemctl enable ${service_name}.service
    if ! quiet systemctl start ${service_name}.service; then
        log_error "Failed to start systemd service ${service_name}"
        log_hint "Check: journalctl -u ${service_name}"
        exit 1
    fi
    log_success "Systemd service configured and started"
elif [ "$init_system" = "procd" ]; then
    # procd service configuration (OpenWrt)
    log_info "Using procd for service management"
    service_file="/etc/init.d/${service_name}"
    cat > "$service_file" << EOF
#!/bin/sh /etc/rc.common

START=99
STOP=10

USE_PROCD=1

PROG="${komari_agent_path}"
ARGS="${komari_args}"

start_service() {
    procd_open_instance
    # 参数逐个追加, 避免整串拼接可能导致的引号/转义问题
    procd_set_param command "\$PROG"
    # shellcheck disable=SC2086
    procd_append_param command \$ARGS
    procd_set_param respawn
    procd_set_param stdout 1
    procd_set_param stderr 1
    procd_set_param user ${service_user}
    procd_close_instance
}

# 移除 killall 版 stop_service:
# USE_PROCD=1 时 rc.common 默认 stop 会通过 procd 正确终止实例,
# 按进程名 killall 反而可能误杀同名进程, 且无法阻止 respawn.

reload_service() {
    stop
    start
}
EOF

    # Set permissions and enable service
    chmod +x "$service_file"
    quiet /etc/init.d/${service_name} enable
    if ! quiet /etc/init.d/${service_name} start; then
        log_error "Failed to start procd service ${service_name}"
        exit 1
    fi
    log_success "procd service configured and started"
elif [ "$init_system" = "launchd" ]; then
    # macOS launchd service configuration
    log_info "Using launchd for service management"
    
    # [[ =~ ]] -> case (POSIX); 判定用户级还是系统级安装
    is_user_install=false
    case "$target_dir" in
        /Users/*) is_user_install=true ;;
    esac
    [ "$EUID" -ne 0 ] && is_user_install=true
    
    if [ "$is_user_install" = true ]; then
        # User-level service (LaunchAgent)
        plist_dir="$HOME/Library/LaunchAgents"
        plist_file="$plist_dir/com.komari.${service_name}.plist"
        log_info "Installing as user-level service (LaunchAgent)"
        mkdir -p "$plist_dir"
        service_user="$(whoami)"
        log_dir="$HOME/Library/Logs"
    else
        # System-level service (LaunchDaemon)
        plist_dir="/Library/LaunchDaemons"
        plist_file="$plist_dir/com.komari.${service_name}.plist"
        log_info "Installing as system-level service (LaunchDaemon)"
        log_dir="/var/log"
    fi
    
    # Create the launchd plist file
    cat > "$plist_file" << EOF
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
    <key>Label</key>
    <string>com.komari.${service_name}</string>
    <key>ProgramArguments</key>
    <array>
        <string>${komari_agent_path}</string>
EOF
    
    # Add program arguments if provided
    if [ -n "$komari_args" ]; then
        echo "$komari_args" | xargs -n1 printf "        <string>%s</string>\n" >> "$plist_file"
    fi
    
    cat >> "$plist_file" << EOF
    </array>
    <key>WorkingDirectory</key>
    <string>${target_dir}</string>
    <key>RunAtLoad</key>
    <true/>
    <key>KeepAlive</key>
    <true/>
    <key>UserName</key>
    <string>${service_user}</string>
    <key>StandardOutPath</key>
    <string>${log_dir}/${service_name}.log</string>
    <key>StandardErrorPath</key>
    <string>${log_dir}/${service_name}.log</string>
</dict>
</plist>
EOF
    
    # Load and start the service
    if [ "$is_user_install" = true ]; then
        # User-level service
        if quiet launchctl bootstrap gui/$(id -u) "$plist_file"; then
            log_success "User-level launchd service configured and started"
        else
            log_error "Failed to load user-level launchd service"
            exit 1
        fi
    else
        # System-level service
        if quiet launchctl bootstrap system "$plist_file"; then
            log_success "System-level launchd service configured and started"
        else
            log_error "Failed to load system-level launchd service"
            exit 1
        fi
    fi
elif [ "$init_system" = "upstart" ]; then
    # Upstart service configuration
    log_info "Using upstart for service management"
    service_file="/etc/init/${service_name}.conf"
    cat > "$service_file" << EOF
# KOMARI Agent
description "Komari Agent Service"

chdir ${target_dir}
start on filesystem or runlevel [2345]
stop on runlevel [!2345]

respawn
respawn limit 10 5
umask 022

console none

setuid ${service_user}

pre-start script
    test -x ${komari_agent_path} || { stop; exit 0; }
end script

# Start
script
    exec ${komari_agent_path} ${komari_args}
end script
EOF
    # enable Upstart unit
    quiet initctl reload-configuration
    if ! quiet initctl start ${service_name}; then
        log_error "Failed to start upstart service ${service_name}"
        exit 1
    fi
    log_success "Upstart service configured and started"
else
    log_error "Unsupported or unknown init system detected: $init_system"
    log_hint "Supported init systems: systemd, openrc, procd, launchd, upstart"
    exit 1
fi

echo ""
if [ -f /etc/NIXOS ]; then
    printf '%b\n' "  ${GREEN}✓${NC} ${WHITE}Komari Agent binary installed${NC}"
    log_hint "NixOS requires declarative service configuration; add the snippet above and rebuild."
else
    printf '%b\n' "  ${GREEN}✓${NC} ${WHITE}Komari Agent installed and running${NC}"
fi
printf '%b\n' "    ${DIM}Service:${NC} ${service_name}   ${DIM}Path:${NC} ${komari_agent_path}"
echo ""
