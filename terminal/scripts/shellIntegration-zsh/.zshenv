# Komari Zsh Shell Integration (.zshenv)
# 仅在首个交互式启动阶段通过临时 ZDOTDIR 引导加载注入的 .zshrc，随后立即恢复原 ZDOTDIR

if [[ -o interactive && -z "${_KOMARI_ZSH_SI_STAGE:-}" ]]; then
  _KOMARI_ZSH_SI_STAGE=1
  if [[ -n "${KOMARI_ORIG_ZDOTDIR+x}" ]]; then
    if [[ -r "${KOMARI_ORIG_ZDOTDIR}/.zshenv" ]]; then
      source "${KOMARI_ORIG_ZDOTDIR}/.zshenv"
    fi
  elif [[ -r "${HOME}/.zshenv" ]]; then
    source "${HOME}/.zshenv"
  fi

  # 若用户 .zshenv 修改了 ZDOTDIR，先暂存，等待 .zshrc 阶段还原
  if [[ -n "${_KOMARI_ZDOTDIR:-}" && "${ZDOTDIR:-}" != "${_KOMARI_ZDOTDIR}" ]]; then
    export KOMARI_USER_ZDOTDIR="${ZDOTDIR:-}"
    export ZDOTDIR="${_KOMARI_ZDOTDIR}"
  fi
else
  if [[ -n "${KOMARI_ORIG_ZDOTDIR+x}" ]]; then
    export ZDOTDIR="${KOMARI_ORIG_ZDOTDIR}"
  else
    unset ZDOTDIR
  fi
  unset KOMARI_ORIG_ZDOTDIR _KOMARI_ZDOTDIR
  if [[ -r "${ZDOTDIR:-$HOME}/.zshenv" ]]; then
    source "${ZDOTDIR:-$HOME}/.zshenv"
  fi
fi
