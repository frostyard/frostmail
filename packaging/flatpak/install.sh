#!/usr/bin/env bash
# Package build/frostmail-wails for the GNOME runtime and install Frostmail
# Dev for this user (ADR-0089). No SDK is needed for this packaging step.
# Its maild runs on the host via dev-mail.sh, not the regular user service.
set -euo pipefail
cd "$(dirname "$0")/../.."
source packaging/flatpak/dev-paths.sh

app=org.frostyard.FrostmailDev
runtime_version=51
out=build/flatpak-dev
prefix=${PREFIX:-$HOME/.local}

if [[ ! -x build/frostmail-wails ]]; then
	echo "build/frostmail-wails is missing; run make wails-build" >&2
	exit 1
fi
if [[ ! -d build/wails-licenses/go || ! -d build/wails-licenses/npm ]]; then
	echo "build/wails-licenses is missing Go or npm licences; run make wails-build" >&2
	exit 1
fi
if ! flatpak info --user org.gnome.Platform//$runtime_version >/dev/null 2>&1 &&
	! flatpak info --system org.gnome.Platform//$runtime_version >/dev/null 2>&1; then
	echo "install the runtime first: flatpak --user install flathub org.gnome.Platform//$runtime_version" >&2
	exit 1
fi

rm -rf "$out"
mkdir -p "$out"
flatpak build-init "$out/app" "$app" org.gnome.Sdk org.gnome.Platform "$runtime_version"
install -Dm755 build/frostmail-wails "$out/app/files/bin/frostmail-dev"
mkdir -p "$out/app/files/share/licenses/$app"
cp -R build/wails-licenses/. "$out/app/files/share/licenses/$app/"
install -Dm644 "packaging/flatpak/$app.desktop" "$out/app/files/share/applications/$app.desktop"
for size in 32 128; do
	install -Dm644 "packaging/icons/${size}x${size}.png" \
		"$out/app/files/share/icons/hicolor/${size}x${size}/apps/$app.png"
done
install -Dm644 packaging/icons/icon.png "$out/app/files/share/icons/hicolor/512x512/apps/$app.png"

# Only the development host socket and read-only parts cache are shared.
# The reader's CSP and the WebKit proxy still block its network access.
flatpak build-finish "$out/app" --command=frostmail-dev \
	--socket=wayland --socket=fallback-x11 --share=ipc --device=dri --share=network \
	--talk-name=org.freedesktop.Notifications \
	--filesystem="xdg-run/$dev_dir" --filesystem="xdg-cache/$dev_dir:ro" \
	--env=FROSTMAIL_SOCKET="$dev_socket" --env=FROSTMAIL_CACHE_DIR="$dev_cache"

flatpak build-export "$out/repo" "$out/app"
flatpak build-bundle "$out/repo" "$out/frostmail-dev.flatpak" "$app"
flatpak --user install -y --noninteractive --reinstall --bundle "$out/frostmail-dev.flatpak"
install -Dm755 packaging/flatpak/frostmail-dev "$prefix/bin/frostmail-dev"
echo "installed $app; start its daemon with packaging/flatpak/dev-mail.sh maild, then run frostmail-dev or choose Frostmail Dev from the app menu"
