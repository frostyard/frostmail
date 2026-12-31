#!/usr/bin/env bash
# Run the Wails client's tests (cmd/frostmail-wails) with its live tests, in
# a real GTK 4 window under Xvfb (make wails-live): the page under the app's
# policy, the hostile corpus in the reader's frame, and the web view's
# navigation policy and the reader's PDF output. Run from the repository
# root, where GTK 4, WebKitGTK 6.0, Xvfb, openbox, xdotool and pdftotext are
# (the nsl machine, CI). The UI must be built first (make wails-ui).
#
# GDK_BACKEND=x11 keeps the window off a desktop's Wayland compositor, and
# Xvfb has no GPU, so WebKitGTK draws on the CPU.
set -euo pipefail

for tool in xvfb-run dbus-run-session openbox xdotool pdftotext; do
	command -v "$tool" >/dev/null || { echo "wails-live: $tool is missing" >&2; exit 1; }
done
[[ -f cmd/frostmail-wails/frontend/dist/index.html ]] || { echo "wails-live: no built UI; run make wails-ui first" >&2; exit 1; }

cd cmd/frostmail-wails
# The tests run the build a person runs: with Wails' production tag
# (plan 0022, Phase 3, row 16). WAILS_LIVE_TAGS=integration leaves it off,
# the run that shows TestNoDeveloperTools fail.
export WAILS_LIVE_TAGS=${WAILS_LIVE_TAGS:-integration,production}
export FROSTMAIL_WEBKIT_SAFE=1 WEBKIT_DISABLE_DMABUF_RENDERER=1 WEBKIT_SKIA_ENABLE_CPU_RENDERING=1 LIBGL_ALWAYS_SOFTWARE=1
export GDK_BACKEND=x11 XDG_SESSION_TYPE=x11
unset WAYLAND_DISPLAY
exec xvfb-run -a -s "-screen 0 1280x860x24" dbus-run-session -- \
	sh -c 'openbox >/dev/null 2>&1 & exec go test -tags "$WAILS_LIVE_TAGS" -count=1 "$@" .' wails-live "$@"
