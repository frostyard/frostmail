#!/usr/bin/env bash
# Provision the nsl `frostmail` machine (Debian 13) with Node, Go and the
# desktop libraries. The host is atomic and cannot install -dev packages.
#
# Run from the repository root on the host (idempotent; safe to re-run):
#   nsl create frostmail --distro debian:13
#   nsl run -m frostmail --root bash dev/nsl/provision.sh "$(id -un)"
#
# nsl's --cloud-init option is specified but deferred (nsl docs/specs/provisioning.md),
# so this script is the provisioning step. Downloads are version-pinned and
# checksum-verified (frostyard/core ADR-0023); bump a pin and its checksum together.
set -euo pipefail

NODE_VERSION=24.24.0
NODE_SHA256=e18f625c59096773a08eabc889e41a9b44a265478ca3ad36441b66f8216dde17
GO_VERSION=1.27.5
GO_SHA256=174b28eaedab04ef98bf14ee72d24122d14f66fcde618c76028b61d9f88fff91

TARGET_USER=${1:?usage: provision.sh USER (the nsl account that builds the app)}
id "$TARGET_USER" >/dev/null

STATE=/var/tmp/frostmail
TMP=$(mktemp -d)
trap 'rm -rf "$TMP"' EXIT

fetch() { # url sha256 dest
	curl -fsSL --retry 3 -o "$3" "$1"
	echo "$2  $3" | sha256sum -c --quiet -
}

export DEBIAN_FRONTEND=noninteractive
apt-get update -q
apt-get install -y -q --no-install-recommends \
	build-essential ca-certificates curl file git make pkg-config wget xz-utils \
	libwebkit2gtk-4.1-dev libxdo-dev libssl-dev libayatana-appindicator3-dev \
	librsvg2-dev webkit2gtk-driver xvfb xauth \
	libgtk-4-dev libwebkitgtk-6.0-dev openbox xdotool dbus-x11 bubblewrap iproute2 poppler-utils imagemagick python3-venv

if [[ "$(/opt/node/bin/node --version 2>/dev/null)" != "v$NODE_VERSION" ]]; then
	fetch "https://nodejs.org/dist/v$NODE_VERSION/node-v$NODE_VERSION-linux-x64.tar.xz" \
		"$NODE_SHA256" "$TMP/node.tar.xz"
	rm -rf "/opt/node-v$NODE_VERSION"
	mkdir -p "/opt/node-v$NODE_VERSION"
	tar -xJf "$TMP/node.tar.xz" -C "/opt/node-v$NODE_VERSION" --strip-components=1
	ln -sfn "/opt/node-v$NODE_VERSION" /opt/node
fi
ln -sf /opt/node/bin/node /opt/node/bin/npm /opt/node/bin/npx /opt/node/bin/corepack /usr/local/bin/
# pnpm comes from corepack, pinned with its hash by the packageManager of the
# UI's package.json (cmd/frostmail-wails/frontend).
corepack enable --install-directory /usr/local/bin

if [[ "$(/usr/local/go/bin/go env GOVERSION 2>/dev/null)" != "go$GO_VERSION" ]]; then
	fetch "https://go.dev/dl/go$GO_VERSION.linux-amd64.tar.gz" "$GO_SHA256" "$TMP/go.tar.gz"
	rm -rf /usr/local/go
	tar -xzf "$TMP/go.tar.gz" -C /usr/local
fi

# Build output and package stores stay machine-local: virtiofs is slow for them
# and SQLite WAL must not live on /mnt/host (docs/adr/0006-development-environment.md).
install -d -o "$TARGET_USER" "$STATE" "$STATE/pnpm-store" "$STATE/maild"

cat >/etc/profile.d/frostmail.sh <<'EOF'
# Written by frostmail dev/nsl/provision.sh.
export PATH=/opt/node/bin:/usr/local/go/bin:$PATH
export COREPACK_ENABLE_DOWNLOAD_PROMPT=0
# Host file edits raise no inotify events inside nsl machines; watchers poll.
export NSL=1
EOF

echo "frostmail machine provisioned: node $NODE_VERSION, go $GO_VERSION"
