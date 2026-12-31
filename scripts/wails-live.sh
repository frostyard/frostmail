#!/usr/bin/env bash
# Run the Wails client's tests (cmd/frostmail-wails) with its live tests, in
# a real GTK 4 window under Xvfb (make wails-live): the page under the app's
# policy, the hostile corpus in the reader's frame, the web view's
# navigation policy, the DNS observer, and the reader's PDF output. Run
# from the repository root with GTK 4, WebKitGTK 6.0, Xvfb, openbox, xdotool,
# bubblewrap and pdftotext (the nsl machine, CI). The UI must be built first
# (make wails-ui).
#
# GDK_BACKEND=x11 keeps the window off a desktop's Wayland compositor, and
# Xvfb has no GPU, so WebKitGTK draws on the CPU.
set -euo pipefail

# go test -exec enters here after compilation, so only the tests (including
# Xvfb and WebKit's child processes) need the offline namespace.
if [[ ${1:-} == --isolated ]]; then
	shift
	dir=$(mktemp -d /tmp/frostmail-live-ns.XXXXXXXX)
	trap 'rm -rf "$dir"' EXIT
	printf 'hosts: dns\n' > "$dir/nsswitch.conf"
	printf 'nameserver 127.0.0.1\n' > "$dir/resolv.conf"
	mkdir -m 700 "$dir/runtime"
	# Only loopback is up. Hide host resolver sockets (including nscd) and
	# bind over the resolver files, following the host's resolv.conf symlink.
	# Allow port 53 in this netns only, then drop the setup capability so
	# WebKit can start its own bubblewrap sandbox normally.
	bwrap --die-with-parent --unshare-net --unshare-pid --cap-add CAP_NET_ADMIN \
		--bind / / --dev-bind /dev /dev --proc /proc --tmpfs /run \
		--ro-bind "$dir/nsswitch.conf" /etc/nsswitch.conf \
		--ro-bind "$dir/resolv.conf" "$(realpath /etc/resolv.conf)" \
		--unsetenv RES_OPTIONS --unsetenv LOCALDOMAIN \
		--setenv XDG_RUNTIME_DIR "$dir/runtime" --setenv FROSTMAIL_LIVE_DNS 1 \
		sh -ec '
			# getaddrinfo with AI_ADDRCONFIG needs addresses other than
			# 127.0.0.1 and ::1. Add documentation addresses to lo only.
			ip address add 192.0.2.1/32 dev lo
			ip -6 address add 2001:db8::1/128 dev lo nodad
			echo 53 > /proc/sys/net/ipv4/ip_unprivileged_port_start
			exec setpriv --inh-caps=-all --ambient-caps=-all \
				xvfb-run -a -s "-screen 0 1280x860x24" dbus-run-session -- \
				sh -c '\''openbox >/dev/null 2>&1 & exec "$@"'\'' wails-live "$@"' wails-live "$@"
	exit
fi

for tool in bwrap ip setpriv xvfb-run dbus-run-session openbox xdotool pdftotext; do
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
exec go test -exec '../../scripts/wails-live.sh --isolated' -tags "$WAILS_LIVE_TAGS" -count=1 "$@" .
