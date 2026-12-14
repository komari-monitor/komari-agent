# Komari Fish Shell Integration (OSC 633)
# 通过 XDG_DATA_DIRS/fish/vendor_conf.d 自动加载

# 从 XDG_DATA_DIRS 中移除临时注入目录，避免传递给后续子进程
if set -q _KOMARI_FISH_XDG_DIR; and set -q XDG_DATA_DIRS
    set -l _komari_cleaned
    for _dir in (string split ':' -- $XDG_DATA_DIRS)
        if test "$_dir" != "$_KOMARI_FISH_XDG_DIR"
            set -a _komari_cleaned $_dir
        end
    end
    set -gx XDG_DATA_DIRS (string join ':' -- $_komari_cleaned)
    set -e _KOMARI_FISH_XDG_DIR
end

status is-interactive; or exit 0
if set -q __komari_fish_si_loaded
    exit 0
end
set -g __komari_fish_si_loaded 1
set -gx KOMARI_SHELL_INTEGRATION 1

function __komari_escape_value --argument-names val
    set -l escaped (string replace -a -- '\\' '\\\\' -- "$val")
    set escaped (string replace -a -- ';' '\\x3b' -- "$escaped")
    set escaped (string replace -a -- \n '\\x0a' -- "$escaped")
    string replace -a -- \r '\\x0d' -- "$escaped"
end

function __komari_fish_prompt --on-event fish_prompt
    set -l _status $status
    if test "$__komari_cmd_executed" = "1"
        set -g __komari_cmd_executed 0
        printf '\e]633;D;%s\a' "$_status"
    else if test "$__komari_initialized" = "1"
        printf '\e]633;D\a'
    end
    set -g __komari_initialized 1
    printf '\e]633;P;Cwd=%s\a' (__komari_escape_value "$PWD")

    # 此时用户 config.fish 已加载，安全包裹现有 fish_prompt 输出 633;A 与 633;B
    if not functions -q __komari_orig_fish_prompt; and functions -q fish_prompt
        functions -c fish_prompt __komari_orig_fish_prompt
        function fish_prompt
            printf '\e]633;A\a'
            __komari_orig_fish_prompt
            printf '\e]633;B\a'
        end
    end
end

function __komari_fish_preexec --on-event fish_preexec
    set -g __komari_cmd_executed 1
    set -l _cmd (string sub -l 2048 -- "$argv[1]")
    printf '\e]633;E;%s\a\e]633;C\a' (__komari_escape_value "$_cmd")
end
