#!/usr/bin/env python3
"""Check a built .deb (frostyard/core ADR-0011, ADR-0058).

    packaging/deb-check.py DEB PACKAGE VERSION [--exec PATH]... [--file PATH]...
                           [--glob PATTERN]... [--absent PATTERN]...
                           [--no-text PATTERN TEXT]... [--line PATH LINE]...
                           [--page PATH BASE]... [--manifest PATH]

It fails unless:
  - the control fields are Package PACKAGE, Version VERSION, Architecture
    amd64 and Depends systemd, and the control archive holds only the
    regular files control and md5sums (so no maintainer scripts, of any
    member type);
  - every data member, read by its exact name, is a directory or a regular
    file whose path is /usr or under /usr (no absolute name, no "." or ".."
    component). No package needs a link, a hard link or a device, so none
    is allowed, and no link can lead out of /usr;
  - every member is owned by uid 0 and gid 0, and none is group- or
    world-writable;
  - each --exec PATH is a regular file with mode 0755 and a nonzero size;
  - each --file PATH is a regular file with a nonzero size;
  - each --glob PATTERN matches at least one regular file with a nonzero
    size, and each --absent PATTERN matches no member. A PATTERN is an
    fnmatch pattern of the install path, whose * also matches "/";
  - no regular file that --no-text PATTERN TEXT's PATTERN matches holds
    the bytes of TEXT;
  - each --line PATH LINE is a regular file with a line exactly equal to LINE;
  - each --page PATH BASE is an HTML page with at least 1 script and 1
    style sheet, whose every script src and link href begins with BASE,
    the URL its directory is served at, and names a nonempty regular file
    of the package under that directory. A page built for another base
    (a desktop build's /assets/…) names files the server does not have;
  - the --manifest PATH is a JSON object whose top-level "version" is VERSION.

It prints the archive's listing, so that CI logs show it. Python's standard
library and dpkg-deb are all it needs.
"""

import argparse
import fnmatch
from html.parser import HTMLParser
import io
import json
import stat
import subprocess
import sys
import tarfile

# The control members nFPM writes for a package with no /etc files and no
# scripts; anything else (a preinst, a postinst, a trigger, a conffiles list)
# is refused, whatever its member type, because a sysext runs no script.
CONTROL_MEMBERS = {"control", "md5sums"}


def dpkg_deb(*args: str) -> bytes:
    return subprocess.run(["dpkg-deb", *args], check=True, capture_output=True).stdout


def member_path(name: str) -> str | None:
    """Return the absolute install path of an archive member, or None when
    its name is absolute or has a "." or ".." component past the leading "./"."""
    if name.startswith("/"):
        return None
    parts = name.split("/")
    if parts and parts[0] == ".":
        parts = parts[1:]
    if parts and parts[-1] == "":
        parts = parts[:-1]  # a directory's trailing slash
    if any(p in ("", ".", "..") for p in parts):
        return None
    return "/" + "/".join(parts)


def under_usr(path: str) -> bool:
    return path == "/usr" or path.startswith("/usr/")


class PageRefs(HTMLParser):
    """The files a page loads: each script's src and each link's href."""

    def __init__(self) -> None:
        super().__init__()
        self.scripts: list[str] = []
        self.links: list[tuple[str, str]] = []  # (rel, href)

    def handle_starttag(self, tag: str, attrs: list[tuple[str, str | None]]) -> None:
        a = dict(attrs)
        if tag == "script" and a.get("src") is not None:
            self.scripts.append(a["src"])
        if tag == "link" and a.get("href") is not None:
            self.links.append(((a.get("rel") or "").lower(), a["href"]))


def page_errors(path: str, base: str, text: str, nonempty: set[str]) -> list[str]:
    """What is wrong with the page at install path `path`, whose directory
    is served at URL `base`: `nonempty` holds the package's nonempty files."""
    refs = PageRefs()
    refs.feed(text)
    errors = []
    if not refs.scripts:
        errors.append(f"{path} loads no script")
    if not any("stylesheet" in rel.split() for rel, _ in refs.links):
        errors.append(f"{path} loads no style sheet")
    root = path.rsplit("/", 1)[0]
    for ref in refs.scripts + [href for _, href in refs.links]:
        if not ref.startswith(base):
            errors.append(f"{path} loads {ref}, which is not under {base}")
            continue
        rel = ref[len(base):].split("?", 1)[0].split("#", 1)[0]
        if rel == "" or any(p in ("", ".", "..") for p in rel.split("/")) or f"{root}/{rel}" not in nonempty:
            errors.append(f"{path} loads {ref}, and the package has no nonempty file {root}/{rel}")
    return errors


def check(deb: str, package: str, version: str, execs: list[str], files: list[str], lines: list[tuple[str, str]], manifest: str | None,
          globs: list[str] = (), absent: list[str] = (), no_text: list[tuple[str, str]] = (),
          pages: list[tuple[str, str]] = ()) -> list[str]:
    errors = []

    fields = {}
    for field in ("Package", "Version", "Architecture", "Depends"):
        fields[field] = dpkg_deb("-f", deb, field).decode().strip()
    want = {"Package": package, "Version": version, "Architecture": "amd64", "Depends": "systemd"}
    for field, value in want.items():
        if fields[field] != value:
            errors.append(f"{field} is {fields[field]!r}, want {value!r}")

    with tarfile.open(fileobj=io.BytesIO(dpkg_deb("--ctrl-tarfile", deb))) as ctrl:
        seen = set()
        for m in ctrl.getmembers():
            path = member_path(m.name)
            if path == "/" and m.isdir():
                continue  # the archive's own "./"
            name = path[1:] if path else None
            if name not in CONTROL_MEMBERS or not m.isreg():
                errors.append(f"control member {m.name!r} is not allowed (only the files control and md5sums; no maintainer scripts)")
            else:
                seen.add(name)
        if "control" not in seen:
            errors.append("the control archive has no control file")

    entries = {}
    with tarfile.open(fileobj=io.BytesIO(dpkg_deb("--fsys-tarfile", deb))) as data:
        for m in data.getmembers():
            link = f" -> {m.linkname}" if m.issym() else ""
            print(f"{stat.filemode(m.mode | _type_bits(m))} {m.uid}/{m.gid} {m.size:>9} {m.name}{link}")
            path = member_path(m.name)
            if path is None or not under_usr(path):
                errors.append(f"member {m.name!r} is not under /usr")
                continue
            if not (m.isdir() or m.isreg()):
                errors.append(f"{path} is not a directory or a regular file (no links)")
            if m.uid != 0 or m.gid != 0:
                errors.append(f"{path} is owned by {m.uid}/{m.gid}, want 0/0")
            if m.mode & 0o022:
                errors.append(f"{path} is group- or world-writable ({oct(m.mode)})")
            if path in entries:
                errors.append(f"{path} is in the archive twice")
            entries[path] = m

        for path in execs:
            m = entries.get(path)
            if m is None or not m.isreg():
                errors.append(f"{path} is missing or not a regular file")
            elif m.mode & 0o7777 != 0o755 or m.size == 0:
                errors.append(f"{path} is not a nonempty file with mode 0755 ({oct(m.mode)}, {m.size} bytes)")
        for path in files:
            m = entries.get(path)
            if m is None or not m.isreg():
                errors.append(f"{path} is missing or not a regular file")
            elif m.size == 0:
                errors.append(f"{path} is empty")
        for pattern in globs:
            if not any(m.isreg() and m.size > 0 and fnmatch.fnmatchcase(path, pattern) for path, m in entries.items()):
                errors.append(f"no nonempty regular file matches {pattern}")
        for pattern in absent:
            for path in sorted(entries):
                if fnmatch.fnmatchcase(path, pattern):
                    errors.append(f"{path} matches {pattern}, which the package must not hold")
        for pattern, text in no_text:
            for path in sorted(entries):
                m = entries[path]
                if m.isreg() and fnmatch.fnmatchcase(path, pattern) and text.encode() in data.extractfile(m).read():
                    errors.append(f"{path} holds {text!r}")
        for path, line in lines:
            m = entries.get(path)
            if m is None or not m.isreg():
                errors.append(f"{path} is missing or not a regular file")
            elif line not in data.extractfile(m).read().decode(errors="replace").splitlines():
                errors.append(f"{path} has no line {line!r}")
        for path, base in pages:
            m = entries.get(path)
            if m is None or not m.isreg():
                errors.append(f"{path} is missing or not a regular file")
                continue
            nonempty = {p for p, e in entries.items() if e.isreg() and e.size > 0}
            errors += page_errors(path, base, data.extractfile(m).read().decode(errors="replace"), nonempty)
        if manifest is not None:
            m = entries.get(manifest)
            if m is None or not m.isreg():
                errors.append(f"{manifest} is missing or not a regular file")
            else:
                try:
                    doc = json.loads(data.extractfile(m).read())
                except ValueError as e:
                    errors.append(f"{manifest} is not JSON: {e}")
                else:
                    got = doc.get("version") if isinstance(doc, dict) else None
                    if got != version:
                        errors.append(f"{manifest} has version {got!r}, want {version!r}")
    return errors


def _type_bits(m: tarfile.TarInfo) -> int:
    if m.isdir():
        return 0o040000
    if m.issym():
        return 0o120000
    if m.isreg():
        return 0o100000
    return 0


def main() -> int:
    p = argparse.ArgumentParser(description="Check a built .deb (frostyard/core ADR-0011, ADR-0058).")
    p.add_argument("deb")
    p.add_argument("package")
    p.add_argument("version")
    p.add_argument("--exec", dest="execs", action="append", default=[], metavar="PATH")
    p.add_argument("--file", dest="files", action="append", default=[], metavar="PATH")
    p.add_argument("--glob", dest="globs", action="append", default=[], metavar="PATTERN")
    p.add_argument("--absent", dest="absent", action="append", default=[], metavar="PATTERN")
    p.add_argument("--no-text", dest="no_text", action="append", default=[], nargs=2, metavar=("PATTERN", "TEXT"))
    p.add_argument("--line", dest="lines", action="append", default=[], nargs=2, metavar=("PATH", "LINE"))
    p.add_argument("--page", dest="pages", action="append", default=[], nargs=2, metavar=("PATH", "BASE"))
    p.add_argument("--manifest", metavar="PATH")
    a = p.parse_args()
    try:
        errors = check(a.deb, a.package, a.version, a.execs, a.files, [tuple(x) for x in a.lines], a.manifest,
                       a.globs, a.absent, [tuple(x) for x in a.no_text], [tuple(x) for x in a.pages])
    except (OSError, subprocess.CalledProcessError, tarfile.TarError) as e:
        detail = getattr(e, "stderr", b"") or b""
        print(f"deb-check: {a.deb}: {e} {detail.decode(errors='replace').strip()}", file=sys.stderr)
        return 1
    for e in errors:
        print(f"deb-check: {a.deb}: {e}", file=sys.stderr)
    if errors:
        return 1
    print(f"deb-check: {a.deb} is ok")
    return 0


if __name__ == "__main__":
    sys.exit(main())
