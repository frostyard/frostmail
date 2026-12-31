# Sourced by the development installer and host maild helper (ADR-0089).
# Ignore FROSTMAIL_* path overrides: neither should accidentally use the
# developer's normal host maild or cache, even from a shell set up for it.
dev_dir=frostmail-flatpak-dev
if [[ ${XDG_RUNTIME_DIR:-} != /* ]]; then
	echo 'Frostmail Dev needs an absolute XDG_RUNTIME_DIR (run from a desktop session)' >&2
	exit 1
fi
dev_socket=$XDG_RUNTIME_DIR/$dev_dir/maild.sock
dev_cache=${XDG_CACHE_HOME:-}
[[ $dev_cache == /* ]] || dev_cache=$HOME/.cache
dev_cache=$dev_cache/$dev_dir
dev_data=${XDG_DATA_HOME:-}
[[ $dev_data == /* ]] || dev_data=$HOME/.local/share
dev_data=$dev_data/$dev_dir
