#!/usr/bin/env python3
"""Copy licence texts for the modules linked into Go binaries, without fetching.

Run from the module directory used to build the binaries (for local replaces).
"""

import json
from pathlib import Path
import re
import subprocess
import sys

LICENCE = re.compile(r"^(licen[cs]e|copying)([._-].*)?$", re.I)
NOTICE = re.compile(r"^(notice|patents)([._-].*)?$", re.I)
EXTRA_NOTICE_DIR = Path(__file__).resolve().parent / "licences" / "go"
# Supplemental notices audited for the shipped module and toolchain versions.
EXTRA_NOTICES = {
    "github.com/wailsapp/wails/v3@v3.2.0": (
        "NOTICE-ringqueue",
        "NOTICE-systray",
    ),
    "github.com/charmbracelet/x/ansi@v0.11.8": ("NOTICE-tmux-colour",),
    "github.com/rivo/uniseg@v0.4.7": ("NOTICE-unicode-15.0.0",),
    "golang.org/x/net@v0.65.0": ("NOTICE-public-suffix-list",),
    "go1.27.5": (
        "NOTICE-inferno-memmove",
        "NOTICE-fiat-crypto",
        "NOTICE-sun-cbrt",
        "NOTICE-cephes-sin-atan",
        "NOTICE-unicode-17.0.0",
    ),
}


def copy_texts(source, target, name):
    files = sorted(f for f in source.iterdir() if f.is_file()) if source.is_dir() else []
    licences = [f for f in files if LICENCE.fullmatch(f.name) and f.read_bytes().strip()]
    if not licences:
        raise ValueError(f"{name}: no licence text in {source}")
    target.mkdir(parents=True, exist_ok=True)
    for file in licences + [f for f in files if NOTICE.fullmatch(f.name)]:
        (target / file.name).write_bytes(file.read_bytes())
    for extra in EXTRA_NOTICES.get(name, ()):
        text = (EXTRA_NOTICE_DIR / name / extra).read_bytes()
        if not text.strip():
            raise ValueError(f"{name}: empty {extra}")
        (target / extra).write_bytes(text)


def go_json(*args):
    return json.loads(subprocess.check_output(["go", *args]))


def main(output, *binaries):
    if not binaries:
        raise ValueError("usage: go-licences.py OUTPUT BINARY [BINARY ...]")
    env = go_json("env", "-json", "GOMODCACHE", "GOROOT", "GOVERSION")
    installed = set()
    for binary in binaries:
        build = go_json("version", "-m", "-json", binary)
        toolchain = build["GoVersion"]
        if toolchain != env["GOVERSION"]:
            raise ValueError(f"{binary}: need {toolchain} for its standard library licence")
        for module in build.get("Deps", []):
            source = module.get("Replace", module)
            if source["Version"] == "(devel)":
                name = f"{module['Path']}@{module['Version']}-local"
                directory = Path(source["Path"])
            else:
                name = f"{source['Path']}@{source['Version']}"
                # The Go module cache escapes capitals with ! and a lowercase letter.
                escaped = re.sub(r"[A-Z]", lambda c: "!" + c[0].lower(), name)
                directory = Path(env["GOMODCACHE"], escaped)
            if name not in installed:
                copy_texts(directory, Path(output, name), name)
                installed.add(name)
    copy_texts(Path(env["GOROOT"]), Path(output, toolchain), toolchain)


if __name__ == "__main__":
    try:
        main(*sys.argv[1:])
    except (OSError, subprocess.CalledProcessError, ValueError, TypeError) as error:
        sys.exit(f"go-licences: {error}")
