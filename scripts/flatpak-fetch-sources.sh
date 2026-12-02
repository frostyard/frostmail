#!/bin/sh
# Fetch the Flatpak's sources before the pinned build action, with a bounded
# retry for a transient download failure (issue #445). Only the download-only
# source phase is retried: the action's build, smoke test, bundle and publish
# stay outside this script and run once, so their failures remain fatal.
#
# The state directory is the action's own, so the sources downloaded here are
# the cache that the build reuses instead of fetching them again.
set -eu

root=$(cd "$(dirname "$0")/.." && pwd)
cd "$root"

manifest=${FLATPAK_MANIFEST:-packaging/flatpak/org.frostyard.Frostmail.json}
build_dir=${FLATPAK_BUILD_DIR:-flatpak_app}
state_dir=${FLATPAK_STATE_DIR:-.flatpak-builder}
attempts=${FLATPAK_FETCH_ATTEMPTS:-3}
delay=${FLATPAK_FETCH_DELAY:-10}

case $attempts in
''|*[!0-9]*|0) echo "flatpak-fetch-sources: FLATPAK_FETCH_ATTEMPTS must be a positive integer" >&2; exit 2 ;;
esac
case $delay in
''|*[!0-9]*) echo "flatpak-fetch-sources: FLATPAK_FETCH_DELAY must be a non-negative integer" >&2; exit 2 ;;
esac

i=1
while :; do
	if flatpak-builder --download-only --disable-rofiles-fuse \
		--install-deps-from=flathub --arch=x86_64 \
		--state-dir "$state_dir" "$build_dir" "$manifest"; then
		exit 0
	fi
	if [ "$i" -ge "$attempts" ]; then
		echo "flatpak-fetch-sources: source download failed after $attempts attempt(s)" >&2
		exit 1
	fi
	echo "flatpak-fetch-sources: attempt $i failed; retrying in ${delay}s" >&2
	[ "$delay" -eq 0 ] || sleep "$delay"
	i=$((i + 1))
done
