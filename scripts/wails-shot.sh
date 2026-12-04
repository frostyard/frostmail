#!/usr/bin/env bash
# Run the Wails client (cmd/frostmail-wails) on made-up mail in a real GTK 4
# window under Xvfb, and take pictures of it. It runs where GTK 4 and
# WebKitGTK 6.0 are (the nsl machine; make wails-shot), on machine-local
# state under /var/tmp/frostmail, away from a real install: its own data,
# socket, app.json, secrets file and single instance.
#
#   scripts/wails-shot.sh OUT_DIR [STEPS_FILE]
#
# STEPS_FILE is a shell fragment run once the window shows, with shot NAME
# (a picture into OUT_DIR/NAME.png), key and click (xdotool) at hand.
# SIZE=WxH is the screen's and the main window's size; DARK=1 gives GTK's
# dark theme, which the page follows.
set -euo pipefail

OUT=${1:?usage: wails-shot.sh OUT_DIR [STEPS_FILE]}
STEPS=${2:-}
APP=${APP_BINARY:-/var/tmp/frostmail/frostmail-wails}
MAILD=${MAILD:-build/maild}
FIXTURE=${FIXTURE:-build/uifixture}
SIZE=${SIZE:-1280x860}
for bin in "$APP" "$MAILD" "$FIXTURE"; do
	[[ -x "$bin" ]] || { echo "wails-shot: $bin is missing" >&2; exit 1; }
done
mkdir -p "$OUT"
OUT=$(cd "$OUT" && pwd)
ROOT=$(pwd)

RUN=$(mktemp -d /var/tmp/frostmail/shot.XXXXXX)
export FROSTMAIL_DATA_DIR=$RUN/data
export FROSTMAIL_CACHE_DIR=$RUN/cache
export FROSTMAIL_SOCKET=$RUN/maild.sock
export XDG_CONFIG_HOME=$RUN/config
# The web view keeps the page's choices (the To-Do Bar, the panes' widths)
# under XDG_DATA_HOME: a run starts with none, and leaves none behind.
export XDG_DATA_HOME=$RUN/share
export XDG_CACHE_HOME=$RUN/xdg-cache
export FROSTMAIL_SECRETS=file
# The made-up accounts have no server: maild serves the store and connects
# to nothing (tools/uifixture, showcase.go).
export FROSTMAIL_SYNC=off
export FROSTMAIL_INSTANCE=shot$$
export FROSTMAIL_OPEN_LOG=$RUN/opened.log
# Xvfb has no GPU: WebKitGTK draws on the CPU.
export FROSTMAIL_WEBKIT_SAFE=1 LIBGL_ALWAYS_SOFTWARE=1 GDK_BACKEND=x11 XDG_SESSION_TYPE=x11 TZ=UTC
unset WAYLAND_DISPLAY
if [[ -n "${DARK:-}" ]]; then export GTK_THEME=Adwaita:dark; else unset GTK_THEME; fi

"$FIXTURE" -out "$FROSTMAIL_DATA_DIR" -showcase "${SHOWCASE:-tools/uifixture/showcase}" >/dev/null

cat >"$RUN/session.sh" <<SESSION
#!/usr/bin/env bash
set -uo pipefail
openbox >/dev/null 2>&1 &
# COMPOSITOR=1 draws shadows and translucency, as a desktop does, when
# xcompmgr is installed: the window's client-side frame then shows.
if [[ -n "${COMPOSITOR:-}" ]] && command -v xcompmgr >/dev/null; then
	xcompmgr -c -r 14 -o 0.35 >/dev/null 2>&1 &
	sleep 1
fi
"$ROOT/$MAILD" >"$RUN/maild.log" 2>&1 &
maild=\$!
for _ in \$(seq 100); do [[ -S "\$FROSTMAIL_SOCKET" ]] && break; sleep 0.1; done
"$APP" >"$RUN/app.log" 2>&1 &
app=\$!
shot() { import -window root "$OUT/\$1.png"; }
key() { xdotool key --clearmodifiers "\$@"; }
click() { xdotool mousemove "\$1" "\$2" click "\${3:-1}"; }
window=""
for _ in \$(seq 150); do
	window=\$(xdotool search --onlyvisible --class org.frostyard.Frostmail 2>/dev/null | head -1) && [[ -n "\$window" ]] && break
	sleep 0.2
done
if [[ -z "\$window" ]]; then
	echo "wails-shot: no window showed" >&2
else
	xdotool windowmove "\$window" 0 0 windowsize "\$window" ${SIZE%x*} ${SIZE#*x} 2>/dev/null || true
	sleep "\${SETTLE:-4}"
	if [[ -n "$STEPS" ]]; then source "$STEPS"; else shot main; fi
fi
kill "\$app" "\$maild" 2>/dev/null
wait "\$app" "\$maild" 2>/dev/null
SESSION
chmod +x "$RUN/session.sh"
xvfb-run -a -s "-screen 0 ${SIZE}x24" dbus-run-session -- "$RUN/session.sh" || true
cp "$RUN/app.log" "$OUT/app.log" 2>/dev/null || true
cp "$RUN/maild.log" "$OUT/maild.log" 2>/dev/null || true
[[ -f "$RUN/opened.log" ]] && cp "$RUN/opened.log" "$OUT/opened.log"
rm -rf "$RUN"
