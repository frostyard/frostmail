#!/bin/sh
# The Flatpak's smoke test, run by flatpak-builder's test-commands
# (docs/plans/0013-m6-the-standalone-desktop-flatpak.md, Phase 3). It runs the
# launcher, maild and mailctl as the Flatpak does, with fakes for what the
# build sandbox lacks: no portal, no display, no session bus. It covers:
#
#   - the state directory and the logs the launcher makes, private (0700,
#     0600), and a launcher whose flatpak-spawn fails still runs the app;
#   - the socket in the app's shared runtime directory, and a log over 1 MiB
#     that turns over;
#   - a second maild on the same data directory, with another socket, that
#     exits with "another maild uses";
#   - a rule written through mailctl that reads back;
#   - the launcher's normal start through a fake flatpak-spawn, which leaves
#     no flatpak-spawn behind, while maild lives on, and the maild it started
#     names the click's helper in FROSTMAIL_APP;
#   - the app's TMPDIR, the app's shared runtime directory, with or without
#     a retired setting;
#   - the app is the Wails client, with a notification's arguments;
#     FROSTMAIL_UI=nsgo, which chose the NSGo client in 0.13.0, and
#     FROSTMAIL_UI=mygo, which chose the MyGo client up to 0.10.0, are each
#     ignored with a line on the error output: the start still runs the
#     Wails client, and never a frostmail-nsgo or a frostmail-app;
#   - a notification's click: the helper runs the app through flatpak-spawn
#     with --latest-version, and runs frostmail here when there is none;
#   - `frostmail --start-maild` in local mode, which starts maild through the
#     fake portal and runs no app, keeps a maild that already answers, and
#     leaves no flatpak-spawn behind; with a retired setting, which starts nothing; and
#     beside a flatpak-spawn that fails, which exits 1 with the launcher's
#     last line on its error output;
#   - a running maild whose build differs from the latest one, which the
#     launcher stops and replaces, and one whose build is equal, or whose
#     latest build is unknown, which it keeps;
#   - a latest-build query that hangs, and one that leaves a detached process
#     holding its output, as a stalled portal does: the launcher keeps the
#     maild and runs the app within its bounds, and leaves no file behind;
#   - a preflight timeout does not block a local start in any launcher mode;
#   - a retired setting: `frostmail --background` exits 1 and starts nothing,
#     a normal start starts no maild and asks no portal, and a maild run
#     directly exits 1 without making a database;
#   - the retired setting appears after preflight: maild exits 1 without
#     making a database;
#   - a socket where something accepts and never answers: the launcher still
#     runs the app within a bound, and leaves no flatpak-spawn behind;
#   - a maild in the Flatpak with FROSTMAIL_SECRETS unset and no Secret
#     Service (no session bus), which keeps no plain file: adding an account
#     fails, its message names `flatpak override --user
#     --env=FROSTMAIL_SECRETS=file org.frostyard.Frostmail`, and no account
#     and no secrets.json are left (ADR-0046).
#
# The fake flatpak-spawn fails, and records the fault, when the launcher
# calls it without --latest-version. A first case checks the fake itself:
# it records the PID of the command it starts before that command runs.
#
# FROSTMAIL_BIN_DIR is where frostmail (the launcher), maild and mailctl
# are; the default is the Flatpak's /app/bin. The test cleans up after itself.

set -eu

bin="${FROSTMAIL_BIN_DIR:-/app/bin}"
# The helpers beside this script, as the manifest copies them (flatpak/).
here="$(cd "$(dirname "$0")" && pwd)"

work="$(mktemp -d)"
pids=
cleanup() {
    # The detached process of the stalled-portal case, when it still runs.
    if [ -s "$work/detached.pid" ]; then
        kill -KILL "$(cat "$work/detached.pid")" 2>/dev/null || true
    fi
    for p in $pids; do
        if alive "$p"; then
            kill -TERM "$p" 2>/dev/null || true
        fi
    done
    # maild is not this shell's child (flatpak-spawn started it): give it up
    # to 10 s before its directories go.
    for p in $pids; do
        for _ in $(seq 1 40); do
            alive "$p" || break
            sleep 0.25
        done
        if alive "$p"; then
            kill -KILL "$p" 2>/dev/null || true
        fi
    done
    rm -rf "$work"
}
trap cleanup EXIT

state="$work/state/frostmail"
config="$work/config/frostmail"
log="$state/maild.log"

# alive PID: true while the process runs (a zombie has ended).
alive() {
    kill -0 "$1" 2>/dev/null || return 1
    case "$(sed -n 's/^State:[[:space:]]*\(.\).*/\1/p' "/proc/$1/status" 2>/dev/null)" in
    Z | "") return 1 ;;
    esac
    return 0
}

fail() {
    echo "smoke test: $*" >&2
    for f in "$SMOKE_SPAWN_FAULT" "$log.1" "$log" "$work/launcher.log"; do
        if [ -f "$f" ]; then
            echo "--- $f" >&2
            tail -n 30 "$f" | tr -d '\000' >&2 || true
        fi
    done
    exit 1
}

# wait_hello: until a maild answers, for up to 20 s.
wait_hello() {
    for _ in $(seq 1 40); do
        if mailctl hello >/dev/null 2>&1; then
            return 0
        fi
        sleep 0.5
    done
    return 1
}

# wait_gone PID: until the process has ended, for up to 10 s.
wait_gone() {
    for _ in $(seq 1 40); do
        alive "$1" || return 0
        sleep 0.25
    done
    return 1
}

# wait_file FILE: until it exists, for up to 10 s.
wait_file() {
    for _ in $(seq 1 40); do
        [ -e "$1" ] && return 0
        sleep 0.25
    done
    return 1
}

# info FILE COMMIT: a stand-in /.flatpak-info.
info() {
    printf '[Application]\nname=org.frostyard.Frostmail\n\n[Instance]\napp-commit=%s\n' "$2" >"$1"
}

# A private runtime directory (mode 0700, as the real one is), home and data.
mkdir -p "$work/run" "$work/home" "$work/data" "$work/bin" "$work/libexec" "$work/held" "$state" "$config"
chmod 0700 "$work/run"
export XDG_RUNTIME_DIR="$work/run" HOME="$work/home" XDG_DATA_HOME="$work/data"
export XDG_STATE_HOME="$work/state" XDG_CONFIG_HOME="$work/config" XDG_CACHE_HOME="$work/cache"
export FLATPAK_ID=org.frostyard.Frostmail
# The Secret Service is absent, as in the build sandbox: maild keeps its
# secrets in a file. No session bus either.
export FROSTMAIL_SECRETS=file
export DBUS_SESSION_BUS_ADDRESS=unix:path="$work/no-bus"
unset FROSTMAIL_SOCKET FROSTMAIL_DATA_DIR FROSTMAIL_CACHE_DIR FROSTMAIL_FLATPAK_INFO

# A fake flatpak-spawn, first on PATH. It drops --latest-version, and runs the
# command with FROSTMAIL_FLATPAK_INFO pointing at the "latest" deployment's
# info file, which the test controls. For `frostmail` it records its own PID
# and its child's, as the portal's spawn does in a sandbox of its own, and
# waits for the child. The app and the Background helper are fakes that leave
# a marker, and exit at once.
cat >"$work/bin/flatpak-spawn" <<'FAKE'
#!/bin/sh
# The launcher must ask for the latest deployment (ADR-0046): without the
# flag, the real portal would run the window's own, perhaps old, build.
if [ "${1:-}" != "--latest-version" ]; then
    echo "fake flatpak-spawn: called without --latest-version: $*" | tee -a "$SMOKE_SPAWN_FAULT" >&2
    exit 2
fi
shift
export FROSTMAIL_FLATPAK_INFO="$SMOKE_LATEST_INFO"
if [ "${1:-}" = "frostmail" ]; then
    echo "$$" >"$SMOKE_SPAWN_PID"
    if [ -n "${SMOKE_SPAWN_FAIL:-}" ]; then
        exit 1
    fi
    # The child records its own PID, and only then becomes the command: the
    # launcher ends this fake with SIGKILL as soon as maild answers, so a
    # write here after the fork could come too late, or never. The rename
    # makes the file appear whole, for a test that waits only until it
    # exists.
    sh -c 'echo "$$" >"$1.tmp" && mv "$1.tmp" "$1" && shift && exec "$@"' sh "$SMOKE_CHILD_PID" "$@" &
    wait "$!"
elif [ -n "${SMOKE_SPAWN_HANG_BUILD:-}" ] && [ "$*" = "maild -build" ]; then
    # A portal that never answers, and ignores SIGTERM (the ignore passes on
    # to sleep): only SIGKILL ends it.
    trap '' TERM
    echo "$$" >"$SMOKE_HANG_PID"
    sleep 60
elif [ -n "${SMOKE_SPAWN_DETACH:-}" ] && [ "$*" = "maild -build" ]; then
    # A process in a session of its own that keeps this command's output open
    # and says nothing, as the portal's new sandbox does; the query itself
    # ends. The launcher's timeout cannot reach it. The fake answers only
    # after the detached process has written its PID, so that the test finds
    # it as it finds the sandbox the portal names: nothing else orders that
    # write before the test reads the file.
    setsid sh -c 'echo $$ >"$1"; exec sleep 60' sh "$SMOKE_DETACHED_PID" &
    tries=0
    while [ ! -s "$SMOKE_DETACHED_PID" ] && [ "$tries" -lt 50 ]; do
        sleep 0.1
        tries=$((tries + 1))
    done
    exit 0
else
    exec "$@"
fi
FAKE
# The client's fake leaves its marks and the arguments it was run with. A
# frostmail-app, the MyGo client's name up to 0.10.0, which the Flatpak no
# longer holds, is there too, to show that the launcher never runs it.
cat >"$work/libexec/frostmail-app" <<'FAKE'
#!/bin/sh
echo "$@" >>"$SMOKE_MARKS/app"
echo "${TMPDIR:-}" >"$SMOKE_MARKS/tmpdir"
printf '%s\n' "$@" >"$SMOKE_MARKS/mygo-args"
FAKE
cat >"$work/libexec/frostmail-request-background" <<'FAKE'
#!/bin/sh
echo run >>"$SMOKE_MARKS/background"
FAKE
cat >"$work/libexec/frostmail-wails" <<'FAKE'
#!/bin/sh
echo "$@" >>"$SMOKE_MARKS/app"
echo "${TMPDIR:-}" >"$SMOKE_MARKS/tmpdir"
printf '%s\n' "$@" >"$SMOKE_MARKS/wails-args"
FAKE
# A frostmail-nsgo, the NSGo client's name in 0.13.0, which the Flatpak no
# longer holds, is there too, to show that the launcher never runs it.
cat >"$work/libexec/frostmail-nsgo" <<'FAKE'
#!/bin/sh
echo "$@" >>"$SMOKE_MARKS/app"
echo "${TMPDIR:-}" >"$SMOKE_MARKS/tmpdir"
printf '%s\n' "$@" >"$SMOKE_MARKS/nsgo-args"
FAKE
chmod +x "$work/libexec/frostmail-wails" "$work/libexec/frostmail-nsgo"
# The click's helper is the real one: the case that runs it puts a fake
# flatpak-spawn, and then a fake frostmail, first on PATH.
cp "$here/open.sh" "$work/libexec/frostmail-open"
chmod +x "$work/bin/flatpak-spawn" "$work/libexec/frostmail-app" "$work/libexec/frostmail-request-background" \
    "$work/libexec/frostmail-open"
mkdir -p "$work/marks"
SMOKE_SPAWN_PID="$work/spawn.pid"
SMOKE_CHILD_PID="$work/maild.pid"
SMOKE_SPAWN_FAULT="$work/spawn.fault"
SMOKE_LATEST_INFO="$work/info-latest"
SMOKE_MARKS="$work/marks"
SMOKE_HANG_PID="$work/hang.pid"
SMOKE_DETACHED_PID="$work/detached.pid"
SMOKE_OPEN_CALLS="$work/open.calls"
export SMOKE_SPAWN_PID SMOKE_CHILD_PID SMOKE_SPAWN_FAULT SMOKE_LATEST_INFO SMOKE_MARKS SMOKE_HANG_PID SMOKE_DETACHED_PID
export SMOKE_OPEN_CALLS
export FROSTMAIL_LIBEXEC_DIR="$work/libexec"
PATH="$work/bin:$bin:$PATH"
export PATH

# A launcher check passes, but the old setting appears before maild opens
# its database. The real daemon must check the setting itself.
cat >"$work/held/maild" <<FAKE
#!/bin/sh
if [ "\${1:-}" = "-check-desktop-config" ]; then
    printf '{"lodge":"https://lodge.test"}\n' >"$config/app.json"
    exit 0
fi
exec "$bin/maild" "\$@"
FAKE
chmod +x "$work/held/maild"

socket="$XDG_RUNTIME_DIR/app/org.frostyard.Frostmail/frostmail/maild.sock"

# --- The fake portal records maild's PID before maild runs: the launcher
# ends flatpak-spawn with SIGKILL as soon as maild answers, so a write after
# that could be lost. The PID file is a FIFO here, which holds a write that
# comes after the command starts, and the command ends the fake at once, as
# the launcher does. The PID must then be in a regular file.
mkdir -p "$work/early"
cat >"$work/early/frostmail" <<'FAKE'
#!/bin/sh
echo "$$" >"$SMOKE_MARKS/early"
kill -KILL "$PPID"
FAKE
chmod +x "$work/early/frostmail"
mkfifo "$work/early.pid"
SMOKE_CHILD_PID="$work/early.pid" PATH="$work/early:$PATH" timeout 10 flatpak-spawn --latest-version frostmail \
    >/dev/null 2>&1 || true
[ -f "$work/early.pid" ] || fail "the fake portal did not record the command's PID before the command ran"
[ "$(cat "$work/early.pid")" = "$(cat "$SMOKE_MARKS/early")" ] ||
    fail "the fake portal recorded PID $(cat "$work/early.pid"), not the command's $(cat "$SMOKE_MARKS/early")"
rm -f "$SMOKE_SPAWN_PID" "$work/early.pid" "$SMOKE_MARKS/early"

# --- 0. The launcher makes the state directory and its logs private, with the
# umask a login session has, and runs the app although flatpak-spawn fails.
rm -rf "$state"
umask 022
SMOKE_SPAWN_FAIL=1 "$bin/frostmail" >"$work/launcher.log" 2>&1
unset SMOKE_SPAWN_FAIL
wait_file "$SMOKE_MARKS/app" || fail "the launcher did not run the app when flatpak-spawn failed"
[ "$(stat -c %a "$state")" = "700" ] || fail "the state directory has mode $(stat -c %a "$state"), not 700"
[ "$(stat -c %a "$log")" = "600" ] || fail "maild.log has mode $(stat -c %a "$log"), not 600"
[ "$(stat -c %a "$state/background.log")" = "600" ] || fail "background.log has mode $(stat -c %a "$state/background.log"), not 600"
grep -q "did not start" "$log" || fail "the launcher did not log that maild did not start"
mailctl hello >/dev/null 2>&1 && fail "a maild answers although flatpak-spawn failed"
rm -f "$SMOKE_SPAWN_PID" "$SMOKE_MARKS/app" "$SMOKE_MARKS/background"

# --- 1. A maild from an older build, and a log over 1 MiB that turns over.
info "$work/info-old" oldcommit
info "$SMOKE_LATEST_INFO" newcommit
dd if=/dev/zero of="$log" bs=1024 count=1025 2>/dev/null
# The subshell leaves maild without a parent in this shell, so that it never
# stays a zombie.
old="$( (FROSTMAIL_FLATPAK_INFO="$work/info-old" "$bin/frostmail" --background </dev/null >/dev/null 2>&1 &
    echo $!) )"
pids="$pids $old"
wait_hello || fail "maild did not answer within 20 s"
alive "$old" || fail "maild $old is not running"
[ -S "$socket" ] || fail "no socket at $socket"
[ -f "$log.1" ] || fail "the old maild log did not move to $log.1"
size="$(wc -c <"$log")"
[ "$size" -le 1048576 ] || fail "maild.log holds $size bytes; want a new log of at most 1 MiB"
got="$(mailctl hello --build)"
[ "$got" = "oldcommit" ] || fail "the first maild reports build '$got', not oldcommit"

# --- 2. A second maild on the same data directory exits at once. Another
# socket shows that the lock, and not the socket check, stops it.
rc=0
FROSTMAIL_SOCKET="$work/second.sock" timeout 10 maild >"$work/second.log" 2>&1 || rc=$?
if [ "$rc" -eq 0 ] || [ "$rc" -eq 124 ] || ! grep -q "another maild uses" "$work/second.log"; then
    cat "$work/second.log" >&2
    fail "a second maild exited with $rc, not an 'another maild uses' error"
fi
mailctl hello >/dev/null || fail "the first maild stopped"

# --- 3. A write through mailctl reads back (a rule needs no network or account).
printf '%s\n' '[{"name":"smoke test rule","enabled":true,"conditions":{"match":"all","conditions":[]},"actions":[{"kind":"read"}]}]' |
    mailctl rules import - >/dev/null || fail "mailctl rules import failed"
mailctl rules ls | grep -q "smoke test rule" || fail "the rule did not read back"

# --- 4. The launcher finds a maild of another build than the latest one,
# stops it, and starts the latest through flatpak-spawn, which ends.
rm -f "$SMOKE_SPAWN_PID" "$SMOKE_CHILD_PID" "$SMOKE_MARKS/app" "$SMOKE_MARKS/background"
"$bin/frostmail" --open-message 1 >"$work/launcher.log" 2>&1
wait_file "$SMOKE_CHILD_PID" || fail "the launcher did not start maild through flatpak-spawn"
spawned="$(cat "$SMOKE_SPAWN_PID" 2>/dev/null || true)"
new="$(cat "$SMOKE_CHILD_PID")"
pids="$pids $new"
wait_gone "$old" || fail "the old maild $old still runs"
wait_hello || fail "the replacement maild did not answer within 20 s"
alive "$new" || fail "the replacement maild $new is not running"
if [ -n "$spawned" ] && alive "$spawned"; then
    fail "flatpak-spawn $spawned outlived the launcher"
fi
got="$(mailctl hello --build)"
[ "$got" = "newcommit" ] || fail "the replacement reports build '$got', not newcommit"
mailctl rules ls | grep -q "smoke test rule" || fail "the rule is gone after the replacement"
wait_file "$SMOKE_MARKS/background" || fail "the launcher did not ask the Background portal"
wait_file "$SMOKE_MARKS/app" || fail "the launcher did not run the app"
[ "$(cat "$SMOKE_MARKS/app")" = "--open-message 1" ] || fail "the app got '$(cat "$SMOKE_MARKS/app")'"
# The app's TMPDIR is the shared runtime directory, never the sandbox's
# private /tmp.
[ "$(cat "$SMOKE_MARKS/tmpdir")" = "$XDG_RUNTIME_DIR/app/org.frostyard.Frostmail" ] ||
    fail "the app's TMPDIR is '$(cat "$SMOKE_MARKS/tmpdir")', not the shared runtime directory"
# maild lives on, with no flatpak-spawn: it holds its own output.
sleep 1
alive "$new" || fail "maild $new ended with flatpak-spawn"
# A click on a notification must leave this sandbox: maild names the helper,
# which asks the portal for a sandbox of its own.
app_env="$(tr '\000' '\n' <"/proc/$new/environ" | sed -n 's/^FROSTMAIL_APP=//p')"
[ "$app_env" = "$work/libexec/frostmail-open" ] ||
    fail "maild $new has FROSTMAIL_APP '$app_env', not the click's helper"

# --- 5. The same build is kept, with the same process, although both builds
# report the same version.
rm -f "$SMOKE_SPAWN_PID" "$SMOKE_CHILD_PID"
"$bin/frostmail" >"$work/launcher.log" 2>&1
[ ! -e "$SMOKE_SPAWN_PID" ] || fail "the launcher started a maild beside one of the latest build"
alive "$new" || fail "the maild of the latest build was stopped"
mailctl hello >/dev/null || fail "the maild of the latest build stopped answering"

# An unknown latest build keeps the running maild too.
SMOKE_LATEST_INFO="$work/no-info"
export SMOKE_LATEST_INFO
"$bin/frostmail" >"$work/launcher.log" 2>&1
[ ! -e "$SMOKE_SPAWN_PID" ] || fail "the launcher started a maild when the latest build was unknown"
alive "$new" || fail "the maild was stopped when the latest build was unknown"
mailctl hello >/dev/null || fail "the maild stopped answering when the latest build was unknown"
SMOKE_LATEST_INFO="$work/info-latest"
export SMOKE_LATEST_INFO

# A latest-build query that hangs and ignores SIGTERM: the launcher's bound
# kills it, keeps the running maild, and still runs the app.
rm -f "$SMOKE_SPAWN_PID" "$SMOKE_MARKS/app"
start="$(date +%s)"
rc=0
SMOKE_SPAWN_HANG_BUILD=1 timeout 40 "$bin/frostmail" >"$work/launcher.log" 2>&1 || rc=$?
took=$(($(date +%s) - start))
[ "$rc" -eq 0 ] || fail "the launcher exited $rc beside a latest-build query that hangs"
[ "$took" -le 20 ] || fail "the launcher took $took s beside a latest-build query that hangs"
[ -e "$SMOKE_MARKS/app" ] || fail "the launcher did not run the app beside a latest-build query that hangs"
hung="$(cat "$SMOKE_HANG_PID" 2>/dev/null || true)"
[ -n "$hung" ] || fail "the latest-build query did not reach the fake portal"
wait_gone "$hung" || fail "the latest-build query $hung outlived the launcher"
[ ! -e "$SMOKE_SPAWN_PID" ] || fail "the launcher started a maild when the latest build did not answer"
alive "$new" || fail "the maild was stopped when the latest build did not answer"

# A latest-build query that leaves a detached process on its output and prints
# no build, as a stalled portal does: the launcher does not wait for that
# process, keeps the maild, and runs the app, all within 20 s (the query's
# bound is 10 s). The outer timeout only ends a launcher that hangs.
rm -f "$SMOKE_SPAWN_PID" "$SMOKE_MARKS/app"
start="$(date +%s)"
rc=0
SMOKE_SPAWN_DETACH=1 timeout 40 "$bin/frostmail" >"$work/launcher.log" 2>&1 || rc=$?
took=$(($(date +%s) - start))
detached="$(cat "$SMOKE_DETACHED_PID" 2>/dev/null || true)"
if [ -z "$detached" ] || ! alive "$detached"; then
    fail "the latest-build query did not leave its detached process"
fi
[ "$rc" -eq 0 ] || fail "the launcher exited $rc beside a detached process on the query's output"
[ "$took" -le 20 ] || fail "the launcher took $took s beside a detached process on the query's output"
[ -e "$SMOKE_MARKS/app" ] || fail "the launcher did not run the app beside a detached process on the query's output"
[ ! -e "$SMOKE_SPAWN_PID" ] || fail "the launcher started a maild beside a detached process on the query's output"
alive "$new" || fail "the maild was stopped beside a detached process on the query's output"
mailctl hello >/dev/null || fail "the maild stopped answering beside a detached process on the query's output"
if ls "$state"/latest-build.* >/dev/null 2>&1; then
    fail "the launcher left a latest-build file in $state"
fi
kill -KILL "$detached" 2>/dev/null || true

# --- 6. `frostmail --start-maild` starts maild through the portal without a
# window. It asks the Background portal and leaves no flatpak-spawn behind.
mailctl shutdown >/dev/null || fail "mailctl shutdown failed before --start-maild"
wait_gone "$new" || fail "maild $new did not stop before --start-maild"
mailctl hello >/dev/null 2>&1 && fail "maild still answers before --start-maild"
rm -f "$SMOKE_SPAWN_PID" "$SMOKE_CHILD_PID" "$SMOKE_MARKS/app" "$SMOKE_MARKS/background"
rc=0
timeout 40 "$bin/frostmail" --start-maild >"$work/start-maild.out" 2>"$work/start-maild.err" || rc=$?
[ "$rc" -eq 0 ] || fail "'frostmail --start-maild' exited with $rc: $(cat "$work/start-maild.err")"
wait_hello || fail "'frostmail --start-maild' started no maild that answers within 20 s"
[ ! -e "$SMOKE_MARKS/app" ] || fail "'frostmail --start-maild' ran the app"
started="$(cat "$SMOKE_CHILD_PID" 2>/dev/null || true)"
[ -n "$started" ] || fail "'frostmail --start-maild' did not start maild through flatpak-spawn"
alive "$started" || fail "the maild $started of 'frostmail --start-maild' is not running"
pids="$pids $started"
spawned="$(cat "$SMOKE_SPAWN_PID" 2>/dev/null || true)"
if [ -n "$spawned" ] && alive "$spawned"; then
    fail "flatpak-spawn $spawned outlived 'frostmail --start-maild'"
fi
wait_file "$SMOKE_MARKS/background" || fail "'frostmail --start-maild' did not ask the Background portal"

# With a maild of the latest build answering, it keeps that one.
rm -f "$SMOKE_SPAWN_PID"
rc=0
timeout 40 "$bin/frostmail" --start-maild >"$work/start-maild.out" 2>"$work/start-maild.err" || rc=$?
[ "$rc" -eq 0 ] || fail "'frostmail --start-maild' exited with $rc beside a running maild"
[ ! -e "$SMOKE_SPAWN_PID" ] || fail "'frostmail --start-maild' started a maild beside one of the latest build"
alive "$started" || fail "'frostmail --start-maild' stopped the maild $started that ran"
mailctl hello >/dev/null || fail "the maild $started stopped answering after 'frostmail --start-maild'"

# --- 7. A slow preflight is not a rejection. Delay only the probe; the
# actual daemon and its locked check are unchanged. Verify all three modes
# with no daemon answering before each start.
mailctl shutdown >/dev/null || fail "mailctl shutdown failed before the slow preflight"
wait_gone "$started" || fail "maild $started did not stop before the slow preflight"
mkdir "$work/slow"
cat >"$work/slow/maild" <<FAKE
#!/bin/sh
if [ "\${1:-}" = "-check-desktop-config" ]; then
    echo probe >>"$work/slow-probes"
    sleep 4
fi
exec "$bin/maild" "\$@"
FAKE
chmod +x "$work/slow/maild"
for mode in --background --start-maild normal; do
    rm -f "$SMOKE_SPAWN_PID" "$SMOKE_CHILD_PID" "$SMOKE_MARKS/app" "$work/slow-probes"
    if [ "$mode" = --background ]; then
        PATH="$work/slow:$PATH" "$bin/frostmail" "$mode" >"$work/slow.log" 2>&1 &
        started=$!
        pids="$pids $started"
    else
        set -- "$mode"
        if [ "$mode" = normal ]; then set --; fi
        PATH="$work/slow:$PATH" timeout 25 "$bin/frostmail" "$@" >"$work/slow.log" 2>&1 ||
            fail "$mode failed with a slow preflight: $(cat "$work/slow.log")"
        started=$(cat "$SMOKE_CHILD_PID" 2>/dev/null || true)
        [ -n "$started" ] || fail "$mode did not start maild with a slow preflight"
        pids="$pids $started"
    fi
    wait_file "$work/slow-probes" || fail "$mode did not run the slow preflight"
    wait_hello || fail "$mode started no answering maild with a slow preflight: $(cat "$work/slow.log")"
    if [ "$mode" = normal ]; then
        [ -e "$SMOKE_MARKS/app" ] || fail "normal start did not open a window"
    else
        [ ! -e "$SMOKE_MARKS/app" ] || fail "$mode opened a window"
    fi
    mailctl shutdown >/dev/null || fail "mailctl shutdown failed after $mode"
    wait_gone "$started" || fail "maild $started did not stop after $mode"
done

# A retired setting still stops --start-maild before it asks a portal.
printf '{"lodge":"https://lodge.test"}\n' >"$config/app.json"

rm -f "$SMOKE_SPAWN_PID" "$SMOKE_CHILD_PID" "$SMOKE_MARKS/app" "$SMOKE_MARKS/background"
rc=0
timeout 20 "$bin/frostmail" --start-maild >"$work/start-maild.out" 2>"$work/start-maild.err" || rc=$?
[ "$rc" -eq 1 ] || fail "'frostmail --start-maild' accepted the retired configuration"
grep -q "server mode was removed" "$work/start-maild.err" || fail "legacy guidance was not shown"
if mailctl hello >/dev/null 2>&1; then
    fail "'frostmail --start-maild' with the retired setting started a maild"
fi
[ ! -e "$SMOKE_SPAWN_PID" ] || fail "'frostmail --start-maild' with the retired setting asked the portal"
[ ! -e "$SMOKE_MARKS/app" ] || fail "'frostmail --start-maild' with the retired setting ran the app"
rm -f "$config/app.json"

# --- 8. A flatpak-spawn that fails: `frostmail --start-maild` exits 1, and its
# error output has the launcher's last line. It never runs the app.

rm -f "$SMOKE_SPAWN_PID" "$SMOKE_MARKS/app" "$SMOKE_MARKS/background"
rc=0
SMOKE_SPAWN_FAIL=1 timeout 40 "$bin/frostmail" --start-maild >"$work/start-maild.out" 2>"$work/start-maild.err" || rc=$?
[ "$rc" -eq 1 ] || fail "'frostmail --start-maild' exited with $rc beside a failing flatpak-spawn, not 1"
grep -q "did not start" "$work/start-maild.err" || fail "'frostmail --start-maild' did not say that maild did not start"
if mailctl hello >/dev/null 2>&1; then
    fail "a maild answers after 'frostmail --start-maild' beside a failing flatpak-spawn"
fi
[ ! -e "$SMOKE_MARKS/app" ] || fail "'frostmail --start-maild' ran the app beside a failing flatpak-spawn"
spawned="$(cat "$SMOKE_SPAWN_PID" 2>/dev/null || true)"
if [ -n "$spawned" ] && alive "$spawned"; then
    fail "flatpak-spawn $spawned outlived a failed 'frostmail --start-maild'"
fi

# --- 9. A retired setting blocks maild but still opens the window.
mailctl hello >/dev/null 2>&1 && fail "maild still answers after mailctl shutdown"

printf '{"lodge":"https://lodge.test"}\n' >"$config/app.json"


# --background exits 1 and starts nothing.
rc=0
timeout 20 "$bin/frostmail" --background >"$work/background.out" 2>&1 || rc=$?
[ "$rc" -eq 1 ] || fail "'frostmail --background' accepted the retired configuration"
if mailctl hello >/dev/null 2>&1; then
    fail "'frostmail --background' with the retired setting started a maild"
fi

# A normal start runs the app only: no maild, no portal request.
rm -f "$SMOKE_SPAWN_PID" "$SMOKE_CHILD_PID" "$SMOKE_MARKS/app" "$SMOKE_MARKS/background"
"$bin/frostmail" >"$work/launcher.log" 2>&1
[ -e "$SMOKE_MARKS/app" ] || fail "the launcher did not run the app with the retired setting"
[ "$(cat "$SMOKE_MARKS/tmpdir")" = "$XDG_RUNTIME_DIR/app/org.frostyard.Frostmail" ] ||
    fail "with the retired setting the app's TMPDIR is '$(cat "$SMOKE_MARKS/tmpdir")', not the shared runtime directory"
sleep 1
[ ! -e "$SMOKE_SPAWN_PID" ] || fail "the launcher started a maild with the retired setting"
[ ! -e "$SMOKE_MARKS/background" ] || fail "the launcher asked the Background portal with the retired setting"
if mailctl hello >/dev/null 2>&1; then
    fail "a maild answers after a normal start with the retired setting"
fi

# The launcher runs the Wails client, and no other, and forwards the selected
# notification's message ID (ADR-0066). The Flatpak build also checks the
# client's installed path. Every start above ran it too.
[ ! -e "$SMOKE_MARKS/mygo-args" ] || fail "a start ran frostmail-app"
[ ! -e "$SMOKE_MARKS/nsgo-args" ] || fail "a start ran frostmail-nsgo"
rm -f "$SMOKE_MARKS/wails-args"
"$bin/frostmail" --open-message 7 >"$work/launcher.log" 2>&1
[ "$(cat "$SMOKE_MARKS/wails-args")" = "$(printf '%s\n' --open-message 7)" ] ||
    fail "the launch did not forward the notification arguments to the Wails client"
[ ! -e "$SMOKE_MARKS/mygo-args" ] || fail "the launch ran frostmail-app"
[ ! -e "$SMOKE_MARKS/nsgo-args" ] || fail "the launch ran frostmail-nsgo"
grep -q FROSTMAIL_UI "$work/launcher.log" && fail "a start with no FROSTMAIL_UI spoke of it: $(cat "$work/launcher.log")"

# FROSTMAIL_UI=nsgo is ignored since the release after 0.13.0 (ADR-0067):
# the launcher says so on its error output and runs the Wails client, with
# the same arguments, and never frostmail-nsgo, though one is there.
rm -f "$SMOKE_MARKS/wails-args"
FROSTMAIL_UI=nsgo "$bin/frostmail" --open-message 9 >"$work/launcher.out" 2>"$work/launcher.log"
[ "$(cat "$SMOKE_MARKS/wails-args" 2>/dev/null)" = "$(printf '%s\n' --open-message 9)" ] ||
    fail "FROSTMAIL_UI=nsgo did not start the Wails client with the notification arguments"
[ ! -e "$SMOKE_MARKS/nsgo-args" ] || fail "FROSTMAIL_UI=nsgo ran frostmail-nsgo"
[ ! -e "$SMOKE_MARKS/mygo-args" ] || fail "FROSTMAIL_UI=nsgo ran frostmail-app"
grep -q 'FROSTMAIL_UI=nsgo is ignored' "$work/launcher.log" ||
    fail "FROSTMAIL_UI=nsgo said nothing on the error output: '$(cat "$work/launcher.log")'"
[ ! -s "$work/launcher.out" ] || fail "FROSTMAIL_UI=nsgo wrote to the standard output: $(cat "$work/launcher.out")"

# FROSTMAIL_UI=mygo is ignored: the launcher says so on its error output
# and runs the Wails client, with the same arguments, and never
# frostmail-app or frostmail-nsgo.
rm -f "$SMOKE_MARKS/wails-args"
FROSTMAIL_UI=mygo "$bin/frostmail" --open-message 8 >"$work/launcher.out" 2>"$work/launcher.log"
[ "$(cat "$SMOKE_MARKS/wails-args")" = "$(printf '%s\n' --open-message 8)" ] ||
    fail "FROSTMAIL_UI=mygo did not start the Wails client with the notification arguments"
[ ! -e "$SMOKE_MARKS/mygo-args" ] || fail "FROSTMAIL_UI=mygo ran frostmail-app"
[ ! -e "$SMOKE_MARKS/nsgo-args" ] || fail "FROSTMAIL_UI=mygo ran frostmail-nsgo"
grep -q 'FROSTMAIL_UI=mygo is ignored' "$work/launcher.log" ||
    fail "FROSTMAIL_UI=mygo said nothing on the error output: '$(cat "$work/launcher.log")'"
[ ! -s "$work/launcher.out" ] || fail "FROSTMAIL_UI=mygo wrote to the standard output: $(cat "$work/launcher.out")"

# maild, run directly, exits 1 before it makes a database.
rc=0
XDG_DATA_HOME="$work/data2" timeout 20 maild >"$work/retired.log" 2>&1 || rc=$?
[ "$rc" -eq 1 ] || fail "maild did not reject the retired configuration (exit $rc): $(cat "$work/retired.log")"
[ ! -e "$work/data2/frostmail/frostmail.db" ] || fail "maild with the retired setting made a database"

# --- 10. A setting appears after the successful preflight. The daemon
# fails before opening its database.
rm -f "$config/app.json"
rc=0
PATH="$work/held:$PATH" XDG_DATA_HOME="$work/data3" timeout 20 "$bin/frostmail" --background >"$work/held.out" 2>&1 || rc=$?
[ "$rc" -eq 1 ] || fail "the held launcher's maild did not reject the retired configuration (exit $rc)"
[ ! -e "$work/data3/frostmail/frostmail.db" ] || fail "the held launcher's maild made a database"
if mailctl hello >/dev/null 2>&1; then
    fail "the held launcher's maild answers with a retired configuration"
fi
[ "$(grep -c lodge "$config/app.json")" -eq 1 ] || fail "app.json did not record the retired setting"

# --- 11. Something accepts on the socket and never answers: the launcher ends
# its probes, starts what it can, and still runs the app within a bound, with
# no flatpak-spawn left behind.
rm -f "$config/app.json"

mkdir -p "$(dirname "$socket")"
rm -f "$socket"
python3 - "$socket" <<'PY' &
import os, socket, sys

s = socket.socket(socket.AF_UNIX)
s.bind(sys.argv[1])
s.listen(8)
held = []
while True:
    conn, _ = s.accept()
    held.append(conn)
PY
silent=$!
pids="$pids $silent"
wait_file "$socket" || fail "the fake socket did not appear"
rm -f "$SMOKE_SPAWN_PID" "$SMOKE_CHILD_PID" "$SMOKE_MARKS/app" "$SMOKE_MARKS/background"
started=$(date +%s)
rc=0
timeout 40 "$bin/frostmail" >"$work/launcher.log" 2>&1 || rc=$?
elapsed=$(($(date +%s) - started))
[ "$rc" -eq 0 ] || fail "the launcher exited with $rc beside a socket that never answers (after $elapsed s)"
[ "$elapsed" -lt 30 ] || fail "the launcher took $elapsed s beside a socket that never answers"
[ -e "$SMOKE_MARKS/app" ] || fail "the launcher did not run the app beside a socket that never answers"
if [ -s "$SMOKE_CHILD_PID" ]; then
    pids="$pids $(cat "$SMOKE_CHILD_PID")"
fi
spawned="$(cat "$SMOKE_SPAWN_PID" 2>/dev/null || true)"
if [ -n "$spawned" ] && alive "$spawned"; then
    fail "flatpak-spawn $spawned outlived the launcher beside a socket that never answers"
fi
kill -KILL "$silent" 2>/dev/null || true

# --- 12. No Secret Service, FROSTMAIL_SECRETS unset: the Flatpak's maild keeps
# no plain file. It runs on a data directory and a socket of its own; adding
# an account fails with the way to keep secrets in a file, and no account and
# no secrets file are left behind (ADR-0046). The session bus is the missing
# one of the environment above.
secdata="$work/data-secrets"
secsock="$work/secrets.sock"
mkdir -p "$secdata"
env -u FROSTMAIL_SECRETS XDG_DATA_HOME="$secdata" FROSTMAIL_SOCKET="$secsock" maild >"$work/secrets-maild.log" 2>&1 &
secmaild=$!
pids="$pids $secmaild"
secctl() { mailctl --socket "$secsock" "$@"; }
for _ in $(seq 1 40); do
    secctl hello >/dev/null 2>&1 && break
    sleep 0.5
done
secctl hello >/dev/null 2>&1 || {
    cat "$work/secrets-maild.log" >&2
    fail "the maild with no Secret Service did not answer within 20 s"
}
grep -q "no Secret Service" "$work/secrets-maild.log" || fail "the maild with no Secret Service did not log it"
rc=0
printf 'not-a-real-password\n' |
    secctl account add smoke@mailtest.test --imap imap.mailtest.test:993/tls --smtp smtp.mailtest.test:587/starttls --password-stdin \
        >"$work/secrets-add.out" 2>&1 || rc=$?
[ "$rc" -ne 0 ] || fail "account add succeeded although no keyring can keep its password"
# mailctl wraps a long error to the terminal's width: join its lines first.
tr -s '[:space:]' ' ' <"$work/secrets-add.out" |
    grep -q "flatpak override --user --env=FROSTMAIL_SECRETS=file org.frostyard.Frostmail" || {
    cat "$work/secrets-add.out" >&2
    fail "the failure does not name the flatpak override command"
}
if grep -q "not-a-real-password" "$work/secrets-add.out" "$work/secrets-maild.log"; then
    fail "a password reached the output or the log"
fi
[ "$(secctl account list | grep -c '@')" -eq 0 ] || fail "an account was added although the probe failed"
[ ! -e "$secdata/frostmail/secrets.json" ] || fail "the maild with no Secret Service made a secrets.json"
secctl shutdown >/dev/null || fail "mailctl shutdown failed for the maild with no Secret Service"
wait_gone "$secmaild" || fail "the maild with no Secret Service $secmaild did not stop"

# --- 13. A notification's click opens the window in a NEW sandbox of the
# latest installed build, never inside maild's. The helper goes to the portal
# with --latest-version; without flatpak-spawn it runs frostmail here.
mkdir -p "$work/openspawn" "$work/nospawn"
cat >"$work/openspawn/flatpak-spawn" <<'FAKE'
#!/bin/sh
printf '%s\n' "$*" >>"$SMOKE_OPEN_CALLS"
FAKE
cat >"$work/nospawn/frostmail" <<'FAKE'
#!/bin/sh
printf '%s\n' "$*" >>"$SMOKE_OPEN_CALLS"
FAKE
chmod +x "$work/openspawn/flatpak-spawn" "$work/nospawn/frostmail"
rm -f "$SMOKE_OPEN_CALLS"
PATH="$work/openspawn:$bin" "$work/libexec/frostmail-open" --open-message 7 ||
    fail "the click's helper failed beside a portal"
[ "$(cat "$SMOKE_OPEN_CALLS" 2>/dev/null)" = "--latest-version frostmail --open-message 7" ] ||
    fail "the click's helper called '$(cat "$SMOKE_OPEN_CALLS" 2>/dev/null)' through the portal, not the latest frostmail --open-message 7"
rm -f "$SMOKE_OPEN_CALLS"
PATH="$work/nospawn" "$work/libexec/frostmail-open" --open-message 7 ||
    fail "the click's helper failed with no flatpak-spawn"
[ "$(cat "$SMOKE_OPEN_CALLS" 2>/dev/null)" = "--open-message 7" ] ||
    fail "the click's helper with no flatpak-spawn ran something else than frostmail"

[ ! -e "$SMOKE_SPAWN_FAULT" ] || fail "the launcher called flatpak-spawn without --latest-version"

echo "smoke test passed"
