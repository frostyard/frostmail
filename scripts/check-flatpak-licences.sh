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
require_text 'Copyright 2014 Brave New Software Project, Inc.' "$root"/go/github.com/wailsapp/wails/v3@*/NOTICE-systray
require_text 'Copyright (c) 2016 Avi Halachmi' "$root"/go/github.com/charmbracelet/x/ansi@*/NOTICE-tmux-colour
require_text 'Copyright © 1991-2022 Unicode, Inc.' "$root"/go/github.com/rivo/uniseg@*/NOTICE-unicode-15.0.0
require_text 'Mozilla Public License Version 2.0' "$root"/go/golang.org/x/net@*/NOTICE-public-suffix-list
require_text 'Lucent Technologies Inc. All rights reserved.' "$root"/go/go1.*/NOTICE-inferno-memmove
require_text 'Copyright (c) 2015-2020 The fiat-crypto Authors' "$root"/go/go1.*/NOTICE-fiat-crypto
require_text 'Copyright (C) 1993 by Sun Microsystems, Inc.' "$root"/go/go1.*/NOTICE-sun-cbrt
require_text 'Copyright 1984, 1987, 1989, 1992, 2000 by Stephen L. Moshier' "$root"/go/go1.*/NOTICE-cephes-sin-atan
require_text 'Copyright © 2001-2024 Unicode, Inc.' "$root"/go/go1.*/NOTICE-unicode-17.0.0
