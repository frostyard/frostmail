#!/bin/sh
# Build the Windows installer, whose program is the Wails client, into
# build/windows-installer (make windows-installer; plan 0022, Phase 4;
# docs/design/desktop.md, Windows).
#
# The script builds the client, maild and mailctl for Windows from this
# checkout, puts them with the notifier and the toast's icon in
# build/windows-installer/pkg, and compiles packaging/windows/frostmail.nsi
# on them with makensis. The client embeds its UI, which is built first
# (make wails-ui): without that build the script stops.
#
# makensis is the one on PATH, or NSIS's own install on Windows. Without
# either, on Windows the script downloads NSIS, pinned and checked against
# its SHA-256, into build/nsis; elsewhere it stops.
#
# Usage: windows-installer.sh NOTIFIER
#   NOTIFIER  frostmail-notify.exe, which cargo builds in app/notify
#
# Environment:
#   FROSTMAIL_VERSION          the release's version: the client's problem
#                              records carry it, and MAJOR.MINOR.PATCH is
#                              the installer's version too; without one
#                              the installer is 0.0.0
#   FROSTMAIL_BUILD_VERSION, FROSTMAIL_BUILD_COMMIT
#                              what maild and mailctl print as their version
#                              and commit; without them, what git says here,
#                              or "dev" and "none"
#   FROSTMAIL_INSTALLER_CHECK  1 builds a check of the installer into
#                              build/windows-installer-check, under names of
#                              its own (packaging/windows/installer-check.nsh),
#                              which installs beside a real install; delete
#                              builds the check whose silent uninstall
#                              deletes the check's mail
set -eu

die() {
	printf 'windows-installer: %s\n' "$*" >&2
	exit 1
}

[ "$#" -eq 1 ] || die 'usage: windows-installer.sh NOTIFIER'
notifier=$1
[ -f "$notifier" ] || die "no notifier at $notifier"
case "$notifier" in
	/* | [A-Za-z]:*) ;;
	*) notifier=$PWD/$notifier ;;
esac
cd "$(dirname "$0")/.."
root=$PWD

# A release's version, MAJOR.MINOR.PATCH, is the installer's.
version=0.0.0
case "${FROSTMAIL_VERSION:-}" in
	*[!0-9.]* | "" | .* | *. | *..*) ;;
	*.*.*.*) ;;
	*.*.*) version=$FROSTMAIL_VERSION ;;
esac

out=build/windows-installer
setup=frostmail-$version-windows-x64-setup.exe
check=${FROSTMAIL_INSTALLER_CHECK:-}
case "$check" in
	"") ;;
	1 | delete)
		out=$out-check
		setup=frostmail-check-$version-windows-x64-setup.exe
		;;
	*) die "FROSTMAIL_INSTALLER_CHECK is '$check'; use 1 or delete" ;;
esac

client=cmd/frostmail-wails
[ -f "$client/frontend/dist/index.html" ] || die "no UI build in $client/frontend/dist: run make wails-ui first, since the client embeds it"

# The 5 files of an install, under the names frostmail.nsi takes them by.
pkg=$out/pkg
rm -rf "$out"
mkdir -p "$pkg"
# maild and mailctl say what they were built from. make reads it from git
# where it runs and passes it in: the build machine's git may not read the
# checkout (a worktree's git folder is elsewhere).
build_version=${FROSTMAIL_BUILD_VERSION:-$(git describe --tags --always --dirty 2>/dev/null || echo dev)}
build_commit=${FROSTMAIL_BUILD_COMMIT:-$(git rev-parse --short HEAD 2>/dev/null || echo none)}
stamp="-X main.version=$build_version -X main.commit=$build_commit"
echo "windows-installer: maild and mailctl are stamped $build_version ($build_commit)"
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "-s -w $stamp -H=windowsgui" -o "$pkg/maild.exe" ./cmd/maild
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "-s -w $stamp" -o "$pkg/mailctl.exe" ./cmd/mailctl
# The client is a GUI program with no cgo, built with Wails' production tag
# as every build a person runs (internal/workflowcheck holds it).
(cd "$client" && GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -tags production -trimpath -ldflags "-s -w -H windowsgui -X main.version=${FROSTMAIL_VERSION:-dev}" -o "$root/$pkg/frostmail.exe" .)
cp "$notifier" "$pkg/frostmail-notify.exe"
cp packaging/icons/128x128.png "$pkg/frostmail.png"
for f in frostmail.exe maild.exe mailctl.exe frostmail-notify.exe frostmail.png; do
	[ -s "$pkg/$f" ] || die "the package has no $f"
done

# NSIS 3.13, the official zip, pinned by its SHA-256 (the release MyGo
# v0.10.0 pinned, from its mirror or from SourceForge).
nsis_version=3.13
nsis_sha256=ba63dffc4410ee89193e1cb5a41989991bd77c61068da17e3156d136b7b0b3d8
makensis=
if command -v makensis >/dev/null 2>&1; then
	makensis=makensis
else
	case "$(uname -s)" in
		MINGW* | MSYS* | CYGWIN*)
			nsis=$PWD/build/nsis/nsis-$nsis_version
			for m in "/c/Program Files (x86)/NSIS/makensis.exe" "/c/Program Files/NSIS/makensis.exe" "$nsis/Bin/makensis.exe"; do
				if [ -f "$m" ]; then
					makensis=$m
					break
				fi
			done
			if [ -z "$makensis" ]; then
				tmp=build/nsis/download
				rm -rf "$tmp" "$nsis"
				mkdir -p "$tmp"
				for url in \
					"https://github.com/egoist/mygo/releases/download/nsis-$nsis_version/nsis-$nsis_version.zip" \
					"https://downloads.sourceforge.net/project/nsis/NSIS%203/$nsis_version/nsis-$nsis_version.zip"; do
					rm -f "$tmp/nsis.zip"
					if curl -fsSL --retry 2 --connect-timeout 30 -o "$tmp/nsis.zip" "$url" &&
						[ "$(sha256sum "$tmp/nsis.zip" | cut -c1-64)" = "$nsis_sha256" ]; then
						echo "windows-installer: downloaded NSIS $nsis_version from $url, SHA-256 $nsis_sha256"
						break
					fi
					echo "windows-installer: $url did not give NSIS $nsis_version with its SHA-256" >&2
					rm -f "$tmp/nsis.zip"
				done
				[ -f "$tmp/nsis.zip" ] || die "could not download NSIS $nsis_version; install NSIS (makensis)"
				if command -v unzip >/dev/null 2>&1; then
					unzip -q "$tmp/nsis.zip" -d "$tmp"
				else
					# Windows' own tar reads a zip.
					/c/Windows/System32/tar.exe -xf "$tmp/nsis.zip" -C "$tmp"
				fi
				# The archive's files are in one top folder.
				top=
				for d in "$tmp"/*/; do
					top=${d%/}
				done
				[ -f "$top/Bin/makensis.exe" ] || die "the NSIS archive holds no Bin/makensis.exe"
				mv "$top" "$nsis"
				rm -rf "$tmp"
				makensis=$nsis/Bin/makensis.exe
			fi
			;;
	esac
fi
[ -n "$makensis" ] || die "no makensis: install NSIS 3.06 or later (the files to install are in $pkg)"

# makensis reads the script from its own folder, so the paths it is given
# are absolute; on Windows, in the form its tools read.
native() {
	if command -v cygpath >/dev/null 2>&1; then
		cygpath -m "$1"
	else
		printf '%s' "$1"
	fi
}
set -- "-DFM_VERSION=$version" "-DFM_SRC=$(native "$root/$pkg")" "-DFM_OUTFILE=$(native "$root/$out/$setup")" "-DFM_ICON=$(native "$root/packaging/icons/icon.ico")"
case "$check" in
	1) set -- "$@" -DFM_CHECK_NAMES ;;
	delete) set -- "$@" -DFM_CHECK_NAMES -DFM_DELETE_SILENT=IDYES ;;
esac

echo "windows-installer: compiling with $makensis $("$makensis" -VERSION)"
"$makensis" -V2 -INPUTCHARSET UTF8 "$@" "$(native "$root/packaging/windows/frostmail.nsi")"
[ -s "$out/$setup" ] || die "makensis wrote no $out/$setup"
ls -l "$out/$setup"
