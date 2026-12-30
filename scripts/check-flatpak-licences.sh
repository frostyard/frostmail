#!/bin/sh
# Check the known supplemental notices in the installed licence tree.
set -eu
root=$1

require_text() {
	marker=$1
	shift
	if [ "$#" -ne 1 ] || ! grep -Fq -- "$marker" "$1"; then
		printf 'Missing licence text "%s" in %s\n' "$marker" "$*" >&2
		return 1
	fi
}

require_text 'Copyright 2017 Andrey Sitnik' "$root"/npm/@wailsio/runtime@*/NOTICE
require_text 'Copyright (c) 2015 Jordan Harband' "$root"/npm/@wailsio/runtime@*/NOTICE
require_text 'Copyright (c) 2020, Big Sky Software' "$root"/npm/@wailsio/runtime@*/NOTICE
require_text 'Copyright (c) 2014-2021 Denis Pushkarev' "$root"/npm/linkifyjs@*/NOTICE-core-js
require_text 'Copyright (c) 2015 Erik Dubbelboer' "$root"/go/github.com/wailsapp/wails/v3@*/NOTICE-ringqueue
require_text 'Mozilla Public License Version 2.0' "$root"/go/golang.org/x/net@*/NOTICE-public-suffix-list
