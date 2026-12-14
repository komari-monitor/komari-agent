# Komari Zsh Shell Integration (.zshrc)
# 立即恢复用户原有 ZDOTDIR，确保嵌套 subshell 或后续配置读取原始路径

if [[ -n "${KOMARI_USER_ZDOTDIR+x}" ]]; then
  if [[ -n "${KOMARI_USER_ZDOTDIR}" ]]; then
    export ZDOTDIR="${KOMARI_USER_ZDOTDIR}"
  else
    unset ZDOTDIR
  fi
elif [[ -n "${KOMARI_ORIG_ZDOTDIR+x}" ]]; then
  export ZDOTDIR="${KOMARI_ORIG_ZDOTDIR}"
else
  unset ZDOTDIR
fi
unset KOMARI_USER_ZDOTDIR KOMARI_ORIG_ZDOTDIR _KOMARI_ZDOTDIR _KOMARI_ZSH_SI_STAGE

# 加载用户原有 .zshrc（兼容 Oh-My-Zsh / Starship / Powerlevel10k）
if [[ -r "${ZDOTDIR:-$HOME}/.zshrc" ]]; then
  source "${ZDOTDIR:-$HOME}/.zshrc"
fi

if [[ -o interactive && -z "${_KOMARI_ZSH_SI_LOADED:-}" ]]; then
  _KOMARI_ZSH_SI_LOADED=1
  export KOMARI_SHELL_INTEGRATION=1

  __komari_escape_value() {
    local v="$1"
    v="${v//\\/\\\\}"
    v="${v//;/\\x3b}"
    v="${v//$'\n'/\\x0a}"
    v="${v//$'\r'/\\x0d}"
    builtin print -rn -- "$v"
  }

  __komari_zsh_apply_prompt_markers() {
    local _a=$'%{\e]633;A\a%}'
    local _b=$'%{\e]633;B\a%}'
    if [[ "${PS1:-}" != *"]633;A"* ]]; then
      PS1="${_a}${PS1:-}"
    fi
    if [[ "${PS1:-}" != *"]633;B"* ]]; then
      PS1="${PS1}${_b}"
    fi
  }

  __komari_zsh_precmd() {
    local _komari_status=$?
    if [[ "${__komari_cmd_executed:-0}" == "1" ]]; then
      __komari_cmd_executed=0
      builtin print -rn -- $'\e]633;D;'"${_komari_status}"$'\a'
    elif [[ "${__komari_initialized:-0}" == "1" ]]; then
      builtin print -rn -- $'\e]633;D\a'
    fi
    __komari_initialized=1
    builtin print -rn -- $'\e]633;P;Cwd='"$(__komari_escape_value "$PWD")"$'\a'
    __komari_zsh_apply_prompt_markers
  }

  __komari_zsh_preexec() {
    __komari_cmd_executed=1
    local _cmd="$1"
    if (( ${#_cmd} > 2048 )); then
      _cmd="${_cmd[1,2048]}"
    fi
    builtin print -rn -- $'\e]633;E;'"$(__komari_escape_value "$_cmd")"$'\a\e]633;C\a'
  }

  autoload -Uz add-zsh-hook
  add-zsh-hook precmd __komari_zsh_precmd
  add-zsh-hook preexec __komari_zsh_preexec
fi
