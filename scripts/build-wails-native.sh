#!/bin/sh
# Build the Wails client (cmd/frostmail-wails, ADR-0066) in native and
# offline package builds. It needs cgo, with GTK 4 and WebKitGTK 6.0 and
# their headers, and the UI already built into
# cmd/frostmail-wails/frontend/dist, which the program embeds: this script
# builds no UI and uses no network (make wails-ui builds the UI).
set -eu
out=${1:?usage: build-wails-native.sh output}
case "$out" in
    /*) ;;
    *) out="$PWD/$out" ;;
esac
cd "$(dirname "$0")/../cmd/frostmail-wails"
# A program compiled without the UI would open an empty window. Its own
# -version says so too, and checks that the page's scripts and stylesheets
# are of this build; this stops before the compile.
if [ ! -s frontend/dist/index.html ]; then
    echo "build-wails-native.sh: cmd/frostmail-wails/frontend/dist holds no built UI; run make wails-ui first" >&2
    exit 1
fi
# FROSTMAIL_VERSION is the release's version, which the client's problem
# records carry (internal/problemrec): a release's build sets it. Any other
# build is "dev", and records nothing.
# The production tag is Wails' own: without it Wails runs in its debug
# mode, where every web view has the engine's developer tools and its own
# menus, and the app's pages come from the server FRONTEND_DEVSERVER_URL
# names (plan 0022, Phase 3, row 16). internal/workflowcheck holds the tag.
CGO_ENABLED=1 go build -tags production -trimpath -ldflags "-s -w -X main.version=${FROSTMAIL_VERSION:-dev}" -o "$out" .
"$out" -version >/dev/null
