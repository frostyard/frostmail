#!/usr/bin/env bash
# Run the development Flatpak's own host maild, or talk to it with mailctl.
set -euo pipefail
cd "$(dirname "$0")/../.."
source packaging/flatpak/dev-paths.sh
case ${1:-} in
	maild|mailctl) bin=$1; shift ;;
	*) echo 'Usage: dev-mail.sh maild|mailctl [ARGS...]' >&2; exit 2 ;;
esac
if [[ ! -x build/$bin ]]; then
	echo "build/$bin is missing; run make build" >&2
	exit 1
fi
export FROSTMAIL_DATA_DIR=$dev_data FROSTMAIL_CACHE_DIR=$dev_cache FROSTMAIL_SOCKET=$dev_socket
export FROSTMAIL_SECRETS=file FROSTMAIL_APP="${PREFIX:-$HOME/.local}/bin/frostmail-dev"
if [[ $bin == maild ]]; then
	export FROSTMAIL_NOTIFICATION_APP_ID=org.frostyard.FrostmailDev
	# The cache bind mount must exist when Flatpak starts, even before maild
	# has decoded any parts. The socket directory is also private by default.
	(umask 077; mkdir -p "$dev_cache" "${dev_socket%/*}")
fi
exec "build/$bin" "$@"
