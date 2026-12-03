#!/usr/bin/env bash
# baton - Claude Code account switcher for macOS and Linux (same features as baton.ps1 on Windows).
#   baton           pick an account (folder rule, else last used), then a chat, and start Claude
#   baton <args>    same, passing <args> to claude (baton -c / baton --resume skip the chat menu)
# Menus: Up/Down or number + Enter, m = manage accounts, q or Esc = cancel.
# After Claude exits: press s to switch account and keep the same chat.
# Works with bash 3.2 (macOS default). Needs node (for the JSON helpers).

ROOT="$HOME/.baton"
# baton fan [run]: fan-out dashboard (see fanout.js)
if [ "$1" = fan ]; then shift; exec node "$ROOT/fanout.js" watch "$@"; fi
MAIN="$HOME/.claude"
LAST="$ROOT/last.txt"
SHARED_DIRS="projects file-history skills plugins commands agents"
SHARED_FILES="settings.json CLAUDE.md"

acc() { node "$ROOT/accounts.js" "$@"; }
say() { printf '%b\n' "$*" >&2; }
now_ms() { echo $(( $(date +%s) * 1000 )); }

# ------------------------------------------------------------------ menu
# menu "Title" <default index> item...   -> MENU_RESULT = index, a letter from MENU_EXTRA, or -1 (cancel)
menu() {
  local title=$1 sel=$2 n i key c1 c2 first=1 up
  shift 2
  local items=("$@"); n=$#
  printf '\n \033[36m%s\033[0m\n \033[2mUp/Down or number, Enter = pick, q = cancel%s\033[0m\n' "$title" "$MENU_HINT" >&2
  while true; do
    [ $first = 1 ] || printf '\033[%dA' "$n" >&2
    first=0
    for ((i = 0; i < n; i++)); do
      if [ $i = "$sel" ]; then printf '\033[2K  \033[30;46m> %d. %s\033[0m\n' $((i + 1)) "${items[$i]}" >&2
      else printf '\033[2K    %d. %s\n' $((i + 1)) "${items[$i]}" >&2; fi
    done
    IFS= read -rsn1 key
    case "$key" in
      $'\033')
        if IFS= read -rsn1 -t 1 c1 && [ "$c1" = "[" ]; then
          IFS= read -rsn1 c2
          case "$c2" in A) sel=$(((sel - 1 + n) % n)) ;; B) sel=$(((sel + 1) % n)) ;; esac
        else MENU_RESULT=-1; return 1; fi ;;
      '') MENU_RESULT=$sel; return 0 ;;
      q | Q) MENU_RESULT=-1; return 1 ;;
      [1-9]) if [ "$key" -le "$n" ]; then MENU_RESULT=$((key - 1)); return 0; fi ;;
      *)
        up=$(printf '%s' "$key" | tr '[:lower:]' '[:upper:]')
        case " $MENU_EXTRA " in *" $up "*) MENU_RESULT=$up; return 0 ;; esac ;;
    esac
  done
}

# ------------------------------------------------------------------ accounts
# Loads the account list into parallel arrays A_NAME A_DIR A_MODEL A_EFFORT A_EMAIL.
load_accounts() {
  A_NAME=(); A_DIR=(); A_MODEL=(); A_EFFORT=(); A_EMAIL=(); A_AGENT=()
  local name dir model effort email folders agent
  while IFS=$'\x1f' read -r name dir model effort email folders agent; do   # \x1f: empty fields keep their place
    [ -n "$name" ] || continue
    A_NAME+=("$name"); A_DIR+=("$dir"); A_MODEL+=("$model"); A_EFFORT+=("$effort"); A_EMAIL+=("$email"); A_AGENT+=("${agent:-claude}")
  done < <(acc list)
}

label() {   # label <index> [tag]
  local i=$1 who extra=""
  who=${A_EMAIL[$i]:-"(not logged in)"}
  [ "${A_AGENT[$i]}" != claude ] && who="[${A_AGENT[$i]}]"
  if [ -n "${A_MODEL[$i]}${A_EFFORT[$i]}" ]; then extra="  [$(echo "${A_MODEL[$i]} ${A_EFFORT[$i]}" | xargs | sed 's# # / #')]"; fi
  printf '%-12s %s%s%s' "${A_NAME[$i]}" "$who" "$extra" "$2"
}

index_of() {   # index_of <name> -> index or -1
  local i
  for ((i = 0; i < ${#A_NAME[@]}; i++)); do [ "${A_NAME[$i]}" = "$1" ] && { echo $i; return; }; done
  echo -1
}

pick_account() {   # pick_account "Title" -> PICKED (index) or 1 = cancel; prompt reused by manage menus
  local title=$1 labels=() i
  load_accounts
  for ((i = 0; i < ${#A_NAME[@]}; i++)); do labels+=("$(label $i)"); done
  MENU_HINT="" MENU_EXTRA="" menu "$title" 0 "${labels[@]}" || return 1
  PICKED=$MENU_RESULT
}

safe_name() { printf '%s' "$1" | tr '[:upper:]' '[:lower:]' | tr -cd 'a-z0-9_-'; }   # same cleanup as accounts.js

read_name() {   # read_name "Prompt" -> NAME_IN ('' = cancel)
  printf ' %s (letters, numbers, - or _; empty = cancel): ' "$1" >&2
  IFS= read -r NAME_IN
}

# ------------------------------------------------------------------ shared setup
sync_shared() {   # sync_shared <dir>: share history, memory, skills... with ~/.claude; settings newest-wins
  local dir=$1 d f a b
  [ -n "$dir" ] || return 0
  mkdir -p "$dir" "$MAIN"
  for d in $SHARED_DIRS; do
    mkdir -p "$MAIN/$d"
    [ -L "$dir/$d" ] && continue
    if [ -d "$dir/$d" ] && [ -n "$(ls -A "$dir/$d" 2>/dev/null)" ]; then say "  note: $dir/$d has its own files, not linking it"; continue; fi
    rmdir "$dir/$d" 2>/dev/null
    ln -s "$MAIN/$d" "$dir/$d"
  done
  for f in $SHARED_FILES; do
    a="$MAIN/$f"; b="$dir/$f"
    if [ ! -e "$a" ] && [ ! -e "$b" ]; then continue; fi
    if [ ! -e "$b" ]; then cp -p "$a" "$b"; elif [ ! -e "$a" ]; then cp -p "$b" "$a"
    elif [ "$a" -nt "$b" ]; then cp -p "$a" "$b"; elif [ "$b" -nt "$a" ]; then cp -p "$b" "$a"; fi
  done
}

remove_dir() {   # deletes an account folder; links are removed first so shared data is never touched
  local dir=$1 d
  [ -n "$dir" ] && [ -d "$dir" ] && [ "$dir" != "$MAIN" ] || return 0
  for d in "$dir"/* "$dir"/.[!.]*; do [ -L "$d" ] && rm "$d"; done
  rm -rf "$dir"
}

# add_flow: ask name (and coding agent when several are installed), create it -> MANAGE_NEW (name) or 1 = cancelled
add_flow() {
  local out agent=claude agents=()
  MANAGE_NEW=""
  read_name "New account name"; [ -n "$NAME_IN" ] || return 1
  while IFS= read -r out; do [ -n "$out" ] && agents+=("$out"); done < <(node "$ROOT/agents.js" installed)
  if [ ${#agents[@]} -gt 1 ]; then
    MENU_HINT="" MENU_EXTRA="" menu "Which coding agent is '$NAME_IN' for?" 0 "${agents[@]}" || return 1
    agent=${agents[$MENU_RESULT]}
  fi
  out=$(acc add "$NAME_IN" "$agent") || return 1
  [ "$agent" = claude ] && sync_shared "$out"
  MANAGE_NEW=$(safe_name "$NAME_IN"); say "  \033[32mAdded '$MANAGE_NEW'.\033[0m"
  return 0
}

# select_agent_chat <index> [handoff-from] -> AGENT_MODE: new | last | pick | handoff; 1 = cancel
select_agent_chat() {
  local i=$1 ag=${A_AGENT[$1]} items=() modes=()
  if [ -n "$2" ]; then items+=("Continue with handoff from $2"); modes+=(handoff); fi
  items+=("New chat" "Continue last $ag chat" "Pick from $ag's list"); modes+=(new last pick)
  MENU_HINT="" MENU_EXTRA="" menu "$ag chat  ($PWD)" 0 "${items[@]}" || return 1
  AGENT_MODE=${modes[$MENU_RESULT]}
}

# start_agent <index> <mode> [prompt] [extra args...]: start codex / copilot through agents.js
start_agent() {
  local i=$1 mode=$2 prompt=$3 kind a b cmd="" envs=() argv=()
  shift 3 2>/dev/null || shift $#
  echo "${A_NAME[$i]}" > "$LAST"
  while IFS=$'\t' read -r kind a b; do
    case "$kind" in CMD) cmd=$a ;; ENV) envs+=("$a=$b") ;; ARG) argv+=("$a") ;; esac
  done < <(node "$ROOT/agents.js" launch "${A_AGENT[$i]}" "${A_DIR[$i]:--}" "${A_MODEL[$i]:--}" "${A_EFFORT[$i]:--}" "$mode" "${prompt:--}")
  [ -n "$cmd" ] || { say "  Could not start ${A_AGENT[$i]}."; return 1; }
  printf '\033]0;%s - %s\007' "${A_AGENT[$i]}" "${A_NAME[$i]}" >&2
  say " \033[32mStarting ${A_AGENT[$i]} as '${A_NAME[$i]}'...\033[0m"
  ( for a in "${envs[@]}"; do export "$a"; done; command "$cmd" "${argv[@]}" "$@" )
}

# ------------------------------------------------------------------ manage
manage() {   # -> MANAGE_NEW = name of an account just added (start it), else ''
  MANAGE_NEW=""
  local items=("Add account" "Rename account" "Delete account" "Use an account for this folder" \
               "Remove this folder's rule" "Default model / effort" "Remove a shared MCP server" "Back")
  local out yn levels i sel cur
  while true; do
    MENU_HINT="" MENU_EXTRA="" menu "Manage accounts" 0 "${items[@]}" || return 0
    case $MENU_RESULT in
      0) add_flow && return 0 ;;
      1) pick_account "Rename which account?" || continue
         read_name "New name for '${A_NAME[$PICKED]}'"; [ -n "$NAME_IN" ] || continue
         if acc rename "${A_NAME[$PICKED]}" "$NAME_IN"; then
           out=$(printf '%s' "$NAME_IN" | tr '[:upper:]' '[:lower:]' | tr -cd 'a-z0-9_-')
           [ -f "$ROOT/usage/${A_NAME[$PICKED]}.json" ] && mv "$ROOT/usage/${A_NAME[$PICKED]}.json" "$ROOT/usage/$out.json"
           [ "$(cat "$LAST" 2>/dev/null)" = "${A_NAME[$PICKED]}" ] && echo "$out" > "$LAST"
           say "  \033[32mRenamed '${A_NAME[$PICKED]}' to '$out' (login and folder unchanged).\033[0m"
         fi ;;
      2) pick_account "Delete which account?" || continue
         printf " Delete '%s' and log it out on this computer? Shared history/memory are kept. (y/N): " "${A_NAME[$PICKED]}" >&2
         read -r yn; case "$yn" in y | Y | yes) ;; *) continue ;; esac
         if out=$(acc remove "${A_NAME[$PICKED]}"); then [ -n "$out" ] && remove_dir "$out"; rm -f "$ROOT/usage/${A_NAME[$PICKED]}.json"; say "  \033[32mDeleted '${A_NAME[$PICKED]}'.\033[0m"; fi ;;
      3) pick_account "Which account should $PWD use?" || continue
         acc bind "${A_NAME[$PICKED]}" "$PWD" && say "  \033[32m$PWD (and its subfolders) will pick '${A_NAME[$PICKED]}' first.\033[0m" ;;
      4) out=$(acc unbind "$PWD"); if [ -n "$out" ]; then say "  \033[32mRemoved rule: $out\033[0m"; else say "  \033[33mNo folder rule applies here.\033[0m"; fi ;;
      5) pick_account "Default model / effort for which account?" || continue
         cur=${A_MODEL[$PICKED]:-none}
         printf " Default model for '%s' (opus, sonnet, fable, haiku or a model id; '-' = none; Enter = keep '%s'): " "${A_NAME[$PICKED]}" "$cur" >&2
         read -r out; [ -n "$out" ] || out="="
         levels=(none low medium high xhigh max); sel=0
         for ((i = 0; i < 6; i++)); do [ "${levels[$i]}" = "${A_EFFORT[$PICKED]:-none}" ] && sel=$i; done
         MENU_HINT="" MENU_EXTRA="" menu "Default effort for '${A_NAME[$PICKED]}'" $sel "${levels[@]}" || continue
         if [ "$MENU_RESULT" = 0 ]; then i="-"; else i=${levels[$MENU_RESULT]}; fi
         acc defaults "${A_NAME[$PICKED]}" "$out" "$i" && say "  \033[32mSaved defaults for '${A_NAME[$PICKED]}' (flags you type still win).\033[0m" ;;
      6) local servers=()
         while IFS= read -r out; do [ -n "$out" ] && servers+=("$out"); done < <(node "$ROOT/mcp-sync.js" --list)
         if [ ${#servers[@]} = 0 ] || [[ "${servers[0]}" == No\ user-level* ]]; then say "  No shared MCP servers."; continue; fi
         MENU_HINT="" MENU_EXTRA="" menu "Remove which MCP server from ALL accounts?" 0 "${servers[@]}" || continue
         out=${servers[$MENU_RESULT]%%  (*}
         printf " Remove MCP server '%s' from every account? (y/N): " "$out" >&2
         read -r yn; case "$yn" in y | Y | yes) node "$ROOT/mcp-sync.js" --remove "$out" >&2 ;; esac ;;
      *) return 0 ;;
    esac
  done
}

# select_account "Title" <preselect name> [rule]  -> SEL (index) or 1 = cancel
select_account() {
  local title=$1 pre=$2 rule="" labels i tag
  while true; do
    load_accounts
    [ "$3" = rule ] && rule=$(acc folder-account "$PWD")
    [ -n "$rule" ] && pre=$rule
    labels=()
    for ((i = 0; i < ${#A_NAME[@]}; i++)); do
      tag=""; [ -n "$rule" ] && [ "${A_NAME[$i]}" = "$rule" ] && tag="  <- this folder"
      labels+=("$(label $i "$tag")")
    done
    labels+=("+ add account")
    i=$(index_of "$pre"); [ "$i" -lt 0 ] && i=0
    MENU_HINT=", m = manage accounts" MENU_EXTRA="M" menu "$title" "$i" "${labels[@]}" || return 1
    if [ "$MENU_RESULT" = M ] || [ "$MENU_RESULT" = ${#A_NAME[@]} ]; then
      if [ "$MENU_RESULT" = M ]; then manage; else
        add_flow
      fi
      if [ -n "$MANAGE_NEW" ]; then load_accounts; SEL=$(index_of "$MANAGE_NEW"); return 0; fi
      continue
    fi
    SEL=$MENU_RESULT; return 0
  done
}

# ------------------------------------------------------------------ chats
ago() {   # ago <ms>
  local m=$(( ($(now_ms) - $1) / 60000 ))
  if [ $m -lt 1 ]; then echo "just now"; elif [ $m -lt 60 ]; then echo "${m}m ago"
  elif [ $m -lt 1440 ]; then echo "$((m / 60))h ago"; else echo "$((m / 1440))d ago"; fi
}

# select_chat [continue-id] [guess] -> CHAT_ARGS (array), CHAT_ID; 1 = cancel
#   guess: the continue-id was worked out from file times (no status line report), so say so
select_chat() {
  local cont=$1 note="" items=() acts=() id mtime title active line
  [ "$2" = guess ] && note=" (best guess)"
  [ -n "$3" ] && { items=("Continue with handoff from $3 (new chat)"); acts=("handoff"); }
  while IFS=$'\t' read -r id mtime title; do
    [ -n "$id" ] || continue
    if [ "$id" = "$cont" ]; then items=("Continue this chat$note:  ${title:0:60}" "${items[@]}"); acts=("resume:$id" "${acts[@]}"); continue; fi
    active=""; [ $(( $(now_ms) - mtime )) -lt 120000 ] && active="  (active now?)"
    items+=("$(printf '%-50s %s%s' "${title:0:48}" "$(ago "$mtime")" "$active")"); acts+=("resume:$id")
  done < <(node "$ROOT/sessions.js" "$PWD" 7 0 --tsv; echo)
  # "New chat" goes right after "Continue this chat" (if present), else first
  if [ ${#acts[@]} -gt 0 ] && [ "${acts[0]}" = handoff ]; then
    items=("${items[0]}" "New chat" "${items[@]:1}"); acts=("${acts[0]}" "new" "${acts[@]:1}")
  elif [ ${#acts[@]} -gt 0 ] && [ "${acts[0]}" = "resume:$cont" ] && [ -n "$cont" ]; then
    items=("${items[0]}" "New chat" "${items[@]:1}"); acts=("${acts[0]}" "new" "${acts[@]:1}")
  else
    items=("New chat" "${items[@]}"); acts=("new" "${acts[@]}")
  fi
  items+=("Older chats... (Claude's full list)"); acts+=("picker")
  MENU_HINT="" MENU_EXTRA="" menu "Chat  ($PWD)" 0 "${items[@]}" || return 1
  line=${acts[$MENU_RESULT]}
  case "$line" in
    new) CHAT_ID=$(node -e "console.log(require('crypto').randomUUID())"); CHAT_ARGS=(--session-id "$CHAT_ID") ;;
    resume:*) CHAT_ID=${line#resume:}; CHAT_ARGS=(--resume "$CHAT_ID") ;;
    handoff) CHAT_ID=$(node -e "console.log(require('crypto').randomUUID())"); CHAT_ARGS=(--session-id "$CHAT_ID" "$HANDOFF_PROMPT") ;;
    *) CHAT_ID=""; CHAT_ARGS=(--resume) ;;
  esac
}

is_session_arg() { case "$1" in -c | --continue | -r | --resume | --session-id | --fork-session | --from-pr | --teleport) return 0 ;; esac; return 1; }

# flags that take a value, so a word after them is that value and not a prompt
is_value_flag() {
  case "$1" in --model | --effort | --permission-mode | --agent | --add-dir | --allowedTools | --allowed-tools | \
    --disallowedTools | --disallowed-tools | --tools | --system-prompt | --append-system-prompt | --settings | \
    --setting-sources | --mcp-config | -n | --name | --fallback-model | --output-format | --input-format | \
    --plugin-dir | --plugin-url | --max-turns | --betas | --json-schema | --max-budget-usd | -w | --worktree | --debug) return 0 ;;
  esac
  return 1
}

# ------------------------------------------------------------------ launch
start_claude() {   # start_claude <index> args...   (RUN_ID: the status line reports this run's chat ID to runs/<RUN_ID>.txt)
  local i=$1; shift
  local args=("$@") has_model="" has_effort="" a
  sync_shared "${A_DIR[$i]}"
  node "$ROOT/mcp-sync.js" >&2
  echo "${A_NAME[$i]}" > "$LAST"
  for a in "${args[@]}"; do
    case "$a" in --model | --model=*) has_model=1 ;; --effort | --effort=*) has_effort=1 ;; esac
  done
  [ -n "${A_EFFORT[$i]}" ] && [ -z "$has_effort" ] && args=(--effort "${A_EFFORT[$i]}" "${args[@]}")
  [ -n "${A_MODEL[$i]}" ] && [ -z "$has_model" ] && args=(--model "${A_MODEL[$i]}" "${args[@]}")
  if [ -z "${A_EMAIL[$i]}" ]; then
    say "\n \033[33m'${A_NAME[$i]}' is not logged in yet. In Claude, type /login and choose your subscription."
    say " Your browser is probably signed in to another Claude account, so: close the page that opens,"
    say " copy the login link Claude prints into a Private/Incognito window, and sign in to the NEW account.\033[0m\n"
  fi
  printf '\033]0;Claude - %s\007' "${A_NAME[$i]}" >&2
  say " \033[32mStarting Claude as '${A_NAME[$i]}'...\033[0m"
  (
    if [ -n "${A_DIR[$i]}" ]; then export CLAUDE_CONFIG_DIR="${A_DIR[$i]}"; else unset CLAUDE_CONFIG_DIR; fi
    [ -n "$RUN_ID" ] && export BATON_RUN_ID="$RUN_ID"
    command claude "${args[@]}"
  )
}

# ------------------------------------------------------------------ main
if [ -n "$BATON_NO_MAIN" ]; then return 0 2>/dev/null || exit 0; fi   # tests: load functions only
mkdir -p "$ROOT"
select_account "Claude account" "$(cat "$LAST" 2>/dev/null)" rule || exit 0
user_args=("$@"); base_args=(); has_session=""; skip=""
for a in "${user_args[@]}"; do
  if [ -n "$skip" ]; then skip=""; case "$a" in -*) ;; *) continue ;; esac; fi
  if is_session_arg "$a"; then has_session=1; case "$a" in -r | --resume | --session-id | --from-pr | --teleport) skip=1 ;; esac; continue; fi
  base_args+=("$a")
done
# a typed prompt (last word that isn't a flag or a flag's value) is sent on the first launch only
switch_args=("${base_args[@]}"); nb=${#base_args[@]}
if [ "$nb" -gt 0 ]; then
  lastw=${base_args[$((nb - 1))]}
  case "$lastw" in
    -*) ;;
    *) if [ "$nb" -eq 1 ]; then switch_args=()
       elif ! is_value_flag "${base_args[$((nb - 2))]}"; then switch_args=("${base_args[@]:0:$((nb - 1))}"); fi ;;
  esac
fi
HANDOFF_PROMPT=""; first=1
if [ "${A_AGENT[$SEL]}" != claude ]; then select_agent_chat "$SEL" || exit 0
elif [ -n "$has_session" ]; then CHAT_ID=""; launch=("${user_args[@]}")
else select_chat || exit 0; launch=("${base_args[@]}" "${CHAT_ARGS[@]}"); fi

while true; do
  used=""; guess=""
  if [ "${A_AGENT[$SEL]}" = claude ]; then
    started=$(now_ms)
    RUN_ID=$(node -e "console.log(require('crypto').randomUUID().replace(/-/g,''))")
    start_claude "$SEL" "${launch[@]}"
    # which chat was just used: 1) exact ID from the status line, 2) the ID baton chose, 3) a guess from file times
    if [ -f "$ROOT/runs/$RUN_ID.txt" ]; then used=$(cat "$ROOT/runs/$RUN_ID.txt"); rm -f "$ROOT/runs/$RUN_ID.txt"; fi
    [ -z "$used" ] && used=$CHAT_ID
    if [ -z "$used" ]; then used=$(node "$ROOT/sessions.js" "$PWD" 1 $((started - 2000)) --tsv | cut -f1); [ -n "$used" ] && guess=guess; fi
  else
    mode=$AGENT_MODE; prompt=""
    if [ "$AGENT_MODE" = handoff ]; then mode=new; prompt=$HANDOFF_PROMPT; fi
    # flags typed after 'baton' are Claude flags (-c, --resume, --model opus ...): never pass them to another tool
    if [ -n "$first" ] && [ ${#user_args[@]} -gt 0 ]; then say "  Note: '${user_args[*]}' are Claude flags, not passed to ${A_AGENT[$SEL]}."; fi
    start_agent "$SEL" "$mode" "$prompt"
  fi
  first=""
  printf '\n \033[36m[s] pass the baton (switch account or agent)   [Enter] quit\033[0m\n' >&2
  IFS= read -rsn1 key
  case "$key" in s | S) ;; *) break ;; esac
  prev=$SEL; prev_agent=${A_AGENT[$SEL]}; prev_name=${A_NAME[$SEL]}; prev_dir=${A_DIR[$SEL]}; other=""
  for n in "${A_NAME[@]}"; do [ "$n" != "$prev_name" ] && { other=$n; break; }; done
  select_account "Pass the baton to" "$other" || break
  if [ "$prev_agent" = claude ] && [ "${A_AGENT[$SEL]}" = claude ]; then
    select_chat "$used" "$guess" || break                         # same chat continues by its ID
    launch=("${switch_args[@]}" "${CHAT_ARGS[@]}")
  else
    # different tool (or a tool without shared history): hand over with a notes file
    HANDOFF_PROMPT=$(node "$ROOT/agents.js" handoff "$PWD" "$prev_agent" "$prev_name" "${used:--}" "${prev_dir:--}")
    from="$prev_agent ($prev_name)"
    if [ "${A_AGENT[$SEL]}" = claude ]; then select_chat "" "" "$from" || break; launch=("${CHAT_ARGS[@]}")
    else select_agent_chat "$SEL" "$from" || break; fi
  fi
done
