#!/system/bin/sh
# mobile-use-vnext managed shell runner, protocol version 1.
#
# Usage: shellrunner.sh <private-dir> <deadline-seconds>
#
# The service has already written <private-dir>/command. This script detaches
# from the invoking shell, runs the command in its own session, keeps a bounded
# output prefix (64 KiB + one block), drains the rest without closing the
# producer pipe while the managed command runs, and writes atomic metadata.
#
# Files:
#   version   protocol version ("1")
#   command   user script (written by the service, never in this script)
#   cmdpid    session/process-group leader PID
#   start     start_v1<TAB>pid<TAB>pgid<TAB>start_ticks<TAB>boot_id
#   exit      natural exit code (decimal), written only before a stop request
#   done      done_v1<TAB>termination<TAB>exit_code<TAB>bytes<TAB>truncated
#   stop      service request to finalize (written before a kill)
#   reason    controlled reason: timeout / cancelled
#   output    retained output prefix (at most 69632 bytes)

dir="$1"
deadline="$2"
[ -n "$dir" ] || exit 2
case "$deadline" in ''|*[!0-9]*) deadline=30 ;; esac
umask 022
mkdir -p "$dir" || exit 2
printf '1\n' > "$dir/version"

out="$dir/output"
: > "$out" || exit 2

read_start_ticks() {
  _p="$1"
  [ -n "$_p" ] && [ -r "/proc/$_p/stat" ] || return 1
  IFS= read -r _line < "/proc/$_p/stat" 2>/dev/null || return 1
  case "$_line" in
    *'('*')'*) ;;
    *) return 1 ;;
  esac
  _tail=${_line##*\)}
  set -f
  set -- $_tail
  set +f
  if [ "$#" -ge 20 ]; then
    shift 19
    case "$1" in
      ''|*[!0-9]*|0) return 1 ;;
      *) printf '%s\n' "$1"; return 0 ;;
    esac
  fi
  return 1
}

pgid_alive() {
  _pid="$1"
  _pgid_want="$2"
  _ticks_want="$3"
  [ -n "$_pgid_want" ] || return 1

  if [ -n "$_pid" ] && IFS= read -r _line < "/proc/$_pid/stat" 2>/dev/null; then
    case "$_line" in
      *'('*')'*)
        _tail=${_line##*\)}
        set -f
        set -- $_tail
        set +f
        if [ "$#" -ge 20 ]; then
          _state="$1"
          _pgid="$3"
          shift 19
          _pticks="$1"
          if [ "$_state" != "Z" ] && [ "$_state" != "X" ] && [ "$_pgid" = "$_pgid_want" ]; then
            if [ -n "$_ticks_want" ] && [ "$_pticks" = "$_ticks_want" ]; then
              return 0
            fi
          fi
        fi
        ;;
    esac
  fi

  for _f in /proc/[0-9]*/stat; do
    [ -r "$_f" ] || continue
    IFS= read -r _line < "$_f" 2>/dev/null || continue
    case "$_line" in
      *'('*')'*) ;;
      *) continue ;;
    esac
    _tail=${_line##*\)}
    set -f
    set -- $_tail
    set +f
    [ "$#" -ge 20 ] || continue
    _state="$1"
    _pgid="$3"
    shift 19
    _pticks="$1"
    [ "$_state" != "Z" ] && [ "$_state" != "X" ] || continue
    [ "$_pgid" = "$_pgid_want" ] || continue
    if [ "$_f" = "/proc/$_pid/stat" ]; then
      if [ -n "$_ticks_want" ] && [ "$_pticks" = "$_ticks_want" ]; then
        return 0
      fi
      continue
    fi
    if [ -n "$_ticks_want" ]; then
      if [ "$_pticks" -ge "$_ticks_want" ] 2>/dev/null; then
        return 0
      fi
      continue
    fi
    return 0
  done
  return 1
}

read_live_watchdog_group() {
  [ -r "$dir/start" ] || return 1
  IFS='	' read -r _tag _spid _spgid _sticks _sboot < "$dir/start" 2>/dev/null || return 1
  [ "$_tag" = "start_v1" ] || return 1
  case "$_spid" in ''|*[!0-9]*|0) return 1 ;; esac
  case "$_spgid" in ''|*[!0-9]*|0) return 1 ;; esac
  case "$_sticks" in ''|*[!0-9]*|0) return 1 ;; esac
  [ -n "$_sboot" ] || return 1
  _lboot=$(cat /proc/sys/kernel/random/boot_id 2>/dev/null)
  [ "$_lboot" = "$_sboot" ] || return 1
  pgid_alive "$_spid" "$_spgid" "$_sticks"
}

# Keep the device deadline even if a service stop request loses its connection
# before the service can finish terminating the group.
(
  waited=0
  while [ "$waited" -lt "$deadline" ]; do
    if [ -e "$dir/done" ]; then
      exit 0
    fi
    sleep 1 2>/dev/null || exit 0
    waited=$((waited+1))
  done
  if [ -e "$dir/done" ]; then
    exit 0
  fi
  read_live_watchdog_group || exit 0
  if [ ! -e "$dir/stop" ]; then
    printf 'timeout\n' > "$dir/reason"
    : > "$dir/stop"
  fi
  kill -TERM -"$_spgid" 2>/dev/null
  sleep 2
  if [ -e "$dir/done" ]; then
    exit 0
  fi
  read_live_watchdog_group || exit 0
  kill -KILL -"$_spgid" 2>/dev/null
) &
watchdog=$!

# First stage: a detached session records its PID (also the process-group
# leader), runs the user script, then records the natural exit code.
# Second stage: keep at most 64 KiB + one 4 KiB block, then drain the rest.
MOBILE_USE_SHELL_DIR="$dir" setsid /system/bin/sh -c '
  dir="$MOBILE_USE_SHELL_DIR"
  echo $$ > "$dir/cmdpid"
  /system/bin/sh "$dir/command" 2>&1
  code=$?
  if [ ! -e "$dir/stop" ]; then
    printf "%s\n" "$code" > "$dir/.exit.tmp"
    mv "$dir/.exit.tmp" "$dir/exit"
  fi
' | setsid /system/bin/sh -c 'dd bs=4096 count=17 2>/dev/null; cat >/dev/null' > "$out" &
reader=$!

pid=""
tries=0
while [ ! -s "$dir/cmdpid" ] && [ "$tries" -lt 100 ]; do
  sleep 0.02 2>/dev/null || sleep 1
  tries=$((tries+1))
done
if [ -r "$dir/cmdpid" ]; then
  pid=$(cat "$dir/cmdpid" 2>/dev/null)
fi
ticks=""
if [ -n "$pid" ]; then
  ticks=$(read_start_ticks "$pid" 2>/dev/null)
fi
boot=""
if [ -r /proc/sys/kernel/random/boot_id ]; then
  boot=$(cat /proc/sys/kernel/random/boot_id 2>/dev/null)
fi
tmp="$dir/.start.tmp"
printf 'start_v1\t%s\t%s\t%s\t%s\n' "$pid" "$pid" "$ticks" "$boot" > "$tmp" && mv "$tmp" "$dir/start"

# Both stop and leader exit can precede the end of the managed group. Give an
# issued KILL time to take effect, then leave no done receipt if the group
# still cannot be proved gone.
watchdog_grace_until=""
while :; do
  if [ -n "$pid" ] && [ -n "$ticks" ] && [ -n "$boot" ]; then
    if ! pgid_alive "$pid" "$pid" "$ticks"; then
      break
    fi
  elif [ -n "$pid" ] && [ -r "$dir/exit" ] && ! kill -0 -"$pid" 2>/dev/null; then
    # A quick command can exit before start_ticks is read. A surviving
    # same-group child would keep the group addressable under our UID.
    break
  elif [ -z "$pid" ] && ! kill -0 "$reader" 2>/dev/null; then
    break
  fi
  if ! kill -0 "$watchdog" 2>/dev/null; then
    IFS=' ' read -r uptime _ < /proc/uptime || exit 1
    now=${uptime%%.*}
    case "$now" in ''|*[!0-9]*) exit 1 ;; esac
    if [ -z "$watchdog_grace_until" ]; then
      watchdog_grace_until=$((now+3))
    fi
    [ "$now" -lt "$watchdog_grace_until" ] || exit 1
  fi
  sleep 0.05 2>/dev/null || sleep 1
done

# Stop the watchdog before finalizing.
kill "$watchdog" 2>/dev/null

# Give the drainer a short flush window, then stop only the drainer. The
# managed command has already ended or was killed by the service; this never
# closes the producer pipe while the managed command is still running.
grace=0
while [ "$grace" -lt 20 ] && kill -0 "$reader" 2>/dev/null; do
  sleep 0.02 2>/dev/null || sleep 1
  grace=$((grace+1))
done
if kill -0 "$reader" 2>/dev/null; then
  kill -TERM -"$reader" 2>/dev/null || kill -TERM "$reader" 2>/dev/null
fi

reason=""
if [ -r "$dir/reason" ]; then
  reason=$(cat "$dir/reason" 2>/dev/null)
fi
code=""
if [ -r "$dir/exit" ]; then
  code=$(cat "$dir/exit" 2>/dev/null)
fi
if [ -n "$code" ]; then
  term=exited
else
  case "$reason" in
    timeout) term=timeout ;;
    cancelled) term=cancelled ;;
    *) if [ -z "$pid" ]; then term=not_started; else term=unknown; fi ;;
  esac
fi
size=$(wc -c < "$out" 2>/dev/null | tr -d ' ')
truncated=0
if [ -n "$size" ] && [ "$size" -gt 65536 ]; then
  truncated=1
fi
tmp="$dir/.done.tmp"
printf 'done_v1\t%s\t%s\t%s\t%s\n' "$term" "$code" "$size" "$truncated" > "$tmp" && mv "$tmp" "$dir/done"
