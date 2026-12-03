package main

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/frostyard/frostmail/internal/config"
)

// appCSP is the policy of every page of the app. Scripts, styles and fonts
// come from the app alone; images from the app (which serves the parts
// cache under /mailpart/) and from data: URLs, as maild embeds a message's
// images (ADR-0014); nothing is fetched from the network. The reader's
// message frame is a srcdoc frame and inherits it (ADR-0005).
const appCSP = "default-src 'self'; img-src 'self' data: blob:; style-src 'self' 'unsafe-inline'; " +
	"font-src 'self' data:; connect-src 'self'; frame-src 'self'; script-src 'self'; " +
	"object-src 'none'; base-uri 'none'; form-action 'none'"

// partCSP is a mail part's own policy: parts are passive content, so an SVG
// or an HTML part opened directly runs no script and loads nothing.
const partCSP = "default-src 'none'; img-src data:; style-src 'unsafe-inline'; sandbox"

// partPrefix is where the app serves maild's parts cache: maild writes
// mailpart://localhost/<path> (render.PartURL), and the page turns that
// into this path on its own origin (frontend/src/lib/partURL.ts).
const partPrefix = "/mailpart/"

// middleware serves the parts cache and gives every other answer of the
// asset server the app's policy.
func (h *host) middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if rel, ok := strings.CutPrefix(r.URL.Path, partPrefix); ok {
			h.servePart(w, r, rel)
			return
		}
		w.Header().Set("Content-Security-Policy", appCSP)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}

// servePart serves one file maild decoded into <cache>/parts, so message
// images and attachments never travel as JSON and the page never touches
// the network for them (docs/specs/rpc-protocol.md).
func (h *host) servePart(w http.ResponseWriter, r *http.Request, rel string) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "", http.StatusMethodNotAllowed)
		return
	}
	paths, err := config.Resolve(h.getenv)
	if err != nil {
		http.Error(w, "", http.StatusInternalServerError)
		return
	}
	full, status := resolvePart(filepath.Join(paths.CacheDir, "parts"), rel, true)
	if status != http.StatusOK {
		http.Error(w, "", status)
		return
	}
	f, err := os.Open(full)
	if err != nil {
		http.Error(w, "", http.StatusNotFound)
		return
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		http.Error(w, "", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", partType(full))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", partCSP)
	w.Header().Set("Cache-Control", "private, max-age=3600")
	http.ServeContent(w, r, "", info.ModTime(), f)
}

// resolvePart resolves a relative path to a file under base, the parts
// cache. Paths are names maild generates, so anything else is refused
// rather than decoded: no "..", no absolute path, no control character, no
// symbolic link that leaves the cache. strict (a URL) also allows only
// ASCII letters, digits and "._-/"; an attachment opened by its path may
// have any Unicode name.
func resolvePart(base, rel string, strict bool) (string, int) {
	if rel == "" || !validPart(rel, strict) {
		return "", http.StatusBadRequest
	}
	for _, part := range strings.Split(rel, "/") {
		if part == "" || part == "." || part == ".." {
			return "", http.StatusBadRequest
		}
	}
	root, err := filepath.EvalSymlinks(base)
	if err != nil {
		return "", http.StatusNotFound
	}
	full, err := filepath.EvalSymlinks(filepath.Join(root, filepath.FromSlash(rel)))
	if err != nil {
		return "", http.StatusNotFound
	}
	if !strings.HasPrefix(full, root+string(filepath.Separator)) {
		return "", http.StatusForbidden
	}
	return full, http.StatusOK
}

func validPart(rel string, strict bool) bool {
	for _, c := range rel {
		switch {
		case c == '\\' || c < 0x20 || c == 0x7f:
			return false
		case !strict:
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '.', c == '_', c == '-', c == '/':
		default:
			return false
		}
	}
	return true
}

// partType is a part's media type by its extension: the passive types the
// page shows, and a download for everything else.
func partType(path string) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".gif":
		return "image/gif"
	case ".webp":
		return "image/webp"
	case ".avif":
		return "image/avif"
	case ".bmp":
		return "image/bmp"
	case ".svg":
		return "image/svg+xml"
	case ".pdf":
		return "application/pdf"
	case ".txt":
		return "text/plain; charset=utf-8"
	}
	return "application/octet-stream"
}
