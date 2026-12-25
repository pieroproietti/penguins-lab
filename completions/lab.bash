# Bash completion per Penguins Lab (./lab / lab)
# shellcheck shell=bash

# Rileva la directory del repository penguins-lab al momento del caricamento
# (funziona anche quando il file è collegato via symlink in ~/.local/share/bash-completion/completions/lab)
if [[ -n "${BASH_SOURCE[0]:-}" && -e "${BASH_SOURCE[0]}" ]]; then
  _lab_src="$(readlink -f -- "${BASH_SOURCE[0]}" 2>/dev/null || printf '%s' "${BASH_SOURCE[0]}")"
  _lab_candidate="${_lab_src%/*/*}"
  if [[ -d "$_lab_candidate/archs" && -d "$_lab_candidate/profiles" ]]; then
    _LAB_DEFAULT_DIR="$_lab_candidate"
  fi
  unset _lab_src _lab_candidate
fi

_lab_find_dir() {
  local cmd="${COMP_WORDS[0]:-}"
  local resolved="" dir="" pathcmd=""

  if [[ "$cmd" == */* && -e "$cmd" ]]; then
    resolved="$(readlink -f -- "$cmd" 2>/dev/null || true)"
    if [[ -n "$resolved" ]]; then
      dir="${resolved%/*}"
    else
      dir="$(cd -- "${cmd%/*}" 2>/dev/null && pwd)"
    fi
    if [[ -d "$dir/archs" && -d "$dir/profiles" ]]; then
      printf '%s\n' "$dir"
      return 0
    fi
  elif [[ -n "$cmd" ]]; then
    pathcmd="$(type -P -- "$cmd" 2>/dev/null || true)"
    if [[ -n "$pathcmd" ]]; then
      resolved="$(readlink -f -- "$pathcmd" 2>/dev/null || printf '%s' "$pathcmd")"
      dir="${resolved%/*}"
      if [[ -d "$dir/archs" && -d "$dir/profiles" ]]; then
        printf '%s\n' "$dir"
        return 0
      fi
    fi
  fi

  if [[ -n "${_LAB_DEFAULT_DIR:-}" && -d "$_LAB_DEFAULT_DIR/archs" && -d "$_LAB_DEFAULT_DIR/profiles" ]]; then
    printf '%s\n' "$_LAB_DEFAULT_DIR"
    return 0
  fi

  if [[ -d "$PWD/archs" && -d "$PWD/profiles" ]]; then
    printf '%s\n' "$PWD"
    return 0
  fi

  return 1
}

_lab_list_archs() {
  local lab_dir="$1" d name
  [[ -n "$lab_dir" && -d "$lab_dir/archs" ]] || return 0
  for d in "$lab_dir"/archs/*/; do
    [[ -f "${d}arch.conf" ]] || continue
    name="${d%/}"
    printf '%s\n' "${name##*/}"
  done
}

_lab_list_profiles() {
  local lab_dir="$1" f name
  [[ -n "$lab_dir" && -d "$lab_dir/profiles" ]] || return 0
  for f in "$lab_dir"/profiles/*.conf; do
    [[ -f "$f" ]] || continue
    name="${f##*/}"
    name="${name%.conf}"
    [[ "$name" == "default" ]] && continue
    printf '%s\n' "$name"
  done
}

_lab_is_profile() {
  local lab_dir="$1" candidate="$2"
  [[ -n "$lab_dir" && -n "$candidate" && "$candidate" != "default" && -f "$lab_dir/profiles/${candidate}.conf" ]]
}

_lab_list_running_archs() {
  local lab_dir="$1" a pidfile pid
  [[ -n "$lab_dir" && -d "$lab_dir/run" ]] || return 0
  for a in $(_lab_list_archs "$lab_dir"); do
    pidfile="$lab_dir/run/${a}.pid"
    if [[ -f "$pidfile" ]]; then
      pid="$(<"$pidfile")"
      pid="${pid//[[:space:]]/}"
      if [[ -n "$pid" ]] && kill -0 "$pid" 2>/dev/null; then
        printf '%s\n' "$a"
      fi
    fi
  done
}

_lab_read_defaults() {
  local lab_dir="$1"
  local conf="$lab_dir/profiles/default.conf"
  if [[ -f "$conf" ]]; then
    (
      # shellcheck source=/dev/null
      source "$conf" 2>/dev/null || true
      printf '%s\n%s\n' "${DEFAULT_SSH_USER:-artisan}" "${REMOTE_TUNNEL_HOST:-fabrica}"
    )
  else
    printf 'artisan\nfabrica\n'
  fi
}

_lab_iso_matches_arch() {
  local name="${1,,}" arch="${2,,}"
  case "$arch" in
    arm64|aarch64)
      [[ "$name" == *arm64* || "$name" == *aarch64* ]]
      ;;
    riscv64)
      [[ "$name" == *riscv64* || "$name" == *riscv* ]]
      ;;
    loongarch64|loong64)
      [[ "$name" == *loongarch64* || "$name" == *loong64* || "$name" == *loongarch* ]]
      ;;
    amd64|x86_64)
      [[ "$name" == *amd64* || "$name" == *x86_64* || "$name" == *x86-64* ]]
      ;;
    *)
      [[ -n "$arch" && "$name" == *"$arch"* ]]
      ;;
  esac
}

_lab_iso_has_foreign_arch() {
  local name="${1,,}"
  [[ "$name" == *amd64* || "$name" == *x86_64* || "$name" == *x86-64* ||
     "$name" == *arm64* || "$name" == *aarch64* ||
     "$name" == *riscv64* || "$name" == *riscv* ||
     "$name" == *loongarch64* || "$name" == *loong64* || "$name" == *loongarch* ||
     "$name" == *i386* || "$name" == *i686* ||
     "$name" == *ppc64* || "$name" == *s390x* ]]
}

_lab_complete_fs_iso() {
  local cur="$1" arch="$2"
  local -a files=() dirs=() arch_files=() untagged_files=()
  local item base

  while IFS= read -r item; do
    [[ -n "$item" ]] && dirs+=("$item")
  done < <(compgen -d -- "$cur")

  while IFS= read -r item; do
    [[ -z "$item" || -d "$item" ]] && continue
    [[ "${item,,}" == *.iso ]] || continue
    files+=("$item")
    base="${item##*/}"
    if _lab_iso_matches_arch "$base" "$arch"; then
      arch_files+=("$item")
    elif ! _lab_iso_has_foreign_arch "$base"; then
      untagged_files+=("$item")
    fi
  done < <(compgen -f -- "$cur")

  compopt -o filenames 2>/dev/null || true
  if (( ${#arch_files[@]} > 0 )); then
    COMPREPLY=("${arch_files[@]}" "${dirs[@]}")
  elif (( ${#untagged_files[@]} > 0 )); then
    COMPREPLY=("${untagged_files[@]}" "${dirs[@]}")
  else
    COMPREPLY=("${files[@]}" "${dirs[@]}")
  fi
}

_lab_complete_iso() {
  local lab_dir="$1" arch="$2" cur="$3"

  # Percorsi espliciti su filesystem (/, ./, ../, ~)
  if [[ "$cur" == /* || "$cur" == ./* || "$cur" == ../* || "$cur" == ~* ]]; then
    _lab_complete_fs_iso "$cur" "$arch"
    return 0
  fi

  local -a tier1=() tier2=() tier3=() subdirs=()
  local f base cand

  if [[ -n "$lab_dir" && -d "$lab_dir/iso" ]]; then
    for f in "$lab_dir"/iso/*; do
      [[ -e "$f" ]] || continue
      base="${f##*/}"
      if [[ -d "$f" ]]; then
        cand="iso/$base"
        [[ "$cand" == "$cur"* ]] && subdirs+=("$cand")
        continue
      fi
      [[ "${base,,}" == *.iso ]] || continue

      # Candidato nella forma 'iso/<nome>.iso' (risolto da lab ovunque)
      cand="iso/$base"
      if [[ "$cand" == "$cur"* ]]; then
        if _lab_iso_matches_arch "$base" "$arch"; then
          tier1+=("$cand")
        elif ! _lab_iso_has_foreign_arch "$base"; then
          tier2+=("$cand")
        else
          tier3+=("$cand")
        fi
      fi

      # Se l'utente digita direttamente il nome ISO senza prefisso 'iso/'
      if [[ -n "$cur" && "$cur" != */* && "$base" == "$cur"* && "$cand" != "$cur"* ]]; then
        if _lab_iso_matches_arch "$base" "$arch"; then
          tier1+=("$base")
        elif ! _lab_iso_has_foreign_arch "$base"; then
          tier2+=("$base")
        else
          tier3+=("$base")
        fi
      fi
    done
  fi

  # ISO presenti nella directory corrente (se diversa da $lab_dir/iso)
  if [[ "$cur" != */* && "$PWD" != "${lab_dir:-}/iso" ]]; then
    for f in "$PWD"/*; do
      [[ -f "$f" ]] || continue
      base="${f##*/}"
      [[ "${base,,}" == *.iso && "$base" == "$cur"* ]] || continue
      if _lab_iso_matches_arch "$base" "$arch"; then
        tier1+=("$base")
      elif ! _lab_iso_has_foreign_arch "$base"; then
        tier2+=("$base")
      else
        tier3+=("$base")
      fi
    done
  fi

  compopt -o filenames 2>/dev/null || true

  if (( ${#tier1[@]} > 0 )); then
    COMPREPLY=("${tier1[@]}" "${subdirs[@]}")
    return 0
  fi

  if (( ${#tier2[@]} > 0 )); then
    COMPREPLY=("${tier2[@]}" "${subdirs[@]}")
    return 0
  fi

  if [[ "$cur" == iso/* ]] && (( ${#tier3[@]} > 0 || ${#subdirs[@]} > 0 )); then
    COMPREPLY=("${tier3[@]}" "${subdirs[@]}")
    return 0
  fi

  if [[ -n "$cur" && "$cur" != */* ]] && (( ${#tier3[@]} > 0 )); then
    local -a local_dirs=()
    local d
    while IFS= read -r d; do
      [[ -n "$d" ]] && local_dirs+=("$d")
    done < <(compgen -d -- "$cur")
    COMPREPLY=("${tier3[@]}" "${local_dirs[@]}")
    return 0
  fi

  _lab_complete_fs_iso "$cur" "$arch"
}

_lab_completion() {
  local cur="${COMP_WORDS[COMP_CWORD]:-}"
  local cword="$COMP_CWORD"
  COMPREPLY=()

  local subcmds="bootstrap status init start connect stop reset completion help"

  if (( cword == 1 )); then
    if [[ "$cur" == -* ]]; then
      mapfile -t COMPREPLY < <(compgen -W "-h --help" -- "$cur")
    else
      mapfile -t COMPREPLY < <(compgen -W "$subcmds" -- "$cur")
    fi
    return 0
  fi

  local cmd="${COMP_WORDS[1]}"
  local lab_dir=""
  lab_dir="$(_lab_find_dir 2>/dev/null || true)"

  local archs="" profiles=""
  if [[ -n "$lab_dir" ]]; then
    archs="$(_lab_list_archs "$lab_dir")"
    profiles="$(_lab_list_profiles "$lab_dir")"
  fi

  case "$cmd" in
    bootstrap)
      if (( cword == 2 )); then
        if [[ "$cur" == -* ]]; then
          mapfile -t COMPREPLY < <(compgen -W "-h --help --all" -- "$cur")
        else
          mapfile -t COMPREPLY < <(compgen -W "$archs all" -- "$cur")
        fi
      fi
      ;;

    status|help|-h|--help)
      ;;

    init)
      case "$cword" in
        2)
          mapfile -t COMPREPLY < <(compgen -W "$archs" -- "$cur")
          ;;
        3)
          mapfile -t COMPREPLY < <(compgen -W "$profiles" -- "$cur")
          ;;
        4)
          mapfile -t COMPREPLY < <(compgen -W "16G 32G 64G 128G" -- "$cur")
          ;;
      esac
      ;;

    start)
      case "$cword" in
        2)
          mapfile -t COMPREPLY < <(compgen -W "$archs" -- "$cur")
          ;;
        3)
          mapfile -t COMPREPLY < <(compgen -W "$profiles" -- "$cur")
          ;;
        4)
          _lab_complete_iso "$lab_dir" "${COMP_WORDS[2]:-}" "$cur"
          ;;
      esac
      ;;

    connect)
      local modes="ssh remmina viewer tunnel"
      [[ "$cur" == remote* ]] && modes="$modes remote-viewer"

      case "$cword" in
        2)
          mapfile -t COMPREPLY < <(compgen -W "$archs" -- "$cur")
          ;;
        3)
          mapfile -t COMPREPLY < <(compgen -W "$profiles $modes" -- "$cur")
          ;;
        4)
          local arg3="${COMP_WORDS[3]:-}"
          if _lab_is_profile "$lab_dir" "$arg3"; then
            mapfile -t COMPREPLY < <(compgen -W "$modes" -- "$cur")
          else
            local -a defs=()
            mapfile -t defs < <(_lab_read_defaults "$lab_dir")
            local def_user="${defs[0]:-artisan}"
            local def_host="${defs[1]:-fabrica}"
            case "$arg3" in
              ssh)
                mapfile -t COMPREPLY < <(compgen -W "$def_user root" -- "$cur")
                ;;
              tunnel)
                mapfile -t COMPREPLY < <(compgen -W "${def_user}@${def_host}" -- "$cur")
                ;;
            esac
          fi
          ;;
        5)
          local arg3="${COMP_WORDS[3]:-}"
          local arg4="${COMP_WORDS[4]:-}"
          if _lab_is_profile "$lab_dir" "$arg3"; then
            local -a defs=()
            mapfile -t defs < <(_lab_read_defaults "$lab_dir")
            local def_user="${defs[0]:-artisan}"
            local def_host="${defs[1]:-fabrica}"
            case "$arg4" in
              ssh)
                mapfile -t COMPREPLY < <(compgen -W "$def_user root" -- "$cur")
                ;;
              tunnel)
                mapfile -t COMPREPLY < <(compgen -W "${def_user}@${def_host}" -- "$cur")
                ;;
            esac
          fi
          ;;
      esac
      ;;

    stop)
      if (( cword == 2 )); then
        if [[ "$cur" == -* ]]; then
          mapfile -t COMPREPLY < <(compgen -W "--all" -- "$cur")
        else
          local -a running=()
          if [[ -n "$lab_dir" ]]; then
            mapfile -t running < <(_lab_list_running_archs "$lab_dir")
          fi
          if (( ${#running[@]} > 0 )); then
            local words_stop="${running[*]}"
            (( ${#running[@]} > 1 )) && words_stop="$words_stop --all"
            mapfile -t COMPREPLY < <(compgen -W "$words_stop" -- "$cur")
          fi
          if (( ${#COMPREPLY[@]} == 0 )); then
            local extra_all="--all"
            [[ "$cur" == a* ]] && extra_all="all --all"
            mapfile -t COMPREPLY < <(compgen -W "$archs $extra_all" -- "$cur")
          fi
        fi
      fi
      ;;

    reset)
      if (( cword == 2 )); then
        mapfile -t COMPREPLY < <(compgen -W "$archs" -- "$cur")
      elif (( cword >= 3 )); then
        local has_profile=0 has_force=0 i tok
        for (( i = 3; i < cword; i++ )); do
          tok="${COMP_WORDS[i]}"
          case "$tok" in
            -f|--force)
              has_force=1
              ;;
            *)
              has_profile=1
              ;;
          esac
        done

        if [[ "$cur" == -* ]]; then
          if (( ! has_force )); then
            mapfile -t COMPREPLY < <(compgen -W "--force -f" -- "$cur")
          fi
        elif (( ! has_profile )); then
          mapfile -t COMPREPLY < <(compgen -W "$profiles" -- "$cur")
        elif (( ! has_force )); then
          mapfile -t COMPREPLY < <(compgen -W "--force" -- "$cur")
        fi
      fi
      ;;

    completion)
      if (( cword == 2 )); then
        if [[ "$cur" == -* ]]; then
          mapfile -t COMPREPLY < <(compgen -W "-h --help" -- "$cur")
        else
          mapfile -t COMPREPLY < <(compgen -W "bash install uninstall" -- "$cur")
        fi
      fi
      ;;
  esac
}

complete -F _lab_completion lab ./lab
