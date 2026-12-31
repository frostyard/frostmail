// Command frostmail-wails is the desktop app on Wails v3
// (docs/adr/0066-draw-the-desktop-app-in-a-wails-window.md): a Go shell with
// the windows, the menus, the tray, the notifications and the line bridge to
// maild, and the React UI of frontend/ in the system's WebKitGTK. All mail
// logic lives in maild (docs/design/overview.md).
package main

import (
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"regexp"
	"strings"

	"github.com/frostyard/std/problems"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/services/notifications"

	"github.com/frostyard/frostmail/internal/config"
	"github.com/frostyard/frostmail/internal/desktop/icons"
	"github.com/frostyard/frostmail/internal/problemrec"
)

// version is the build's version: a release's is stamped at its build, and
// any other build is "dev", which records no problem (internal/problemrec).
var version = "dev"

// appID is the app's id on the desktop: its GTK application id, the name of
// its desktop entry, and the Flatpak's id.
const appID = config.AppID

// devAppID matches the local installer's separate Flatpak and desktop file.
const devAppID = "org.frostyard.FrostmailDev"

func desktopIdentity(getenv func(string) string) (id, name string) {
	if getenv("FLATPAK_ID") == devAppID {
		return devAppID, "Frostmail Dev"
	}
	return appID, "Frostmail"
}

// inAppFlatpak is true for both sandboxes for operations on window-side
// files. config.InFlatpak is release-only (its maild and store are bundled).
func inAppFlatpak(getenv func(string) string) bool {
	return config.InFlatpak(getenv) || getenv("FLATPAK_ID") == devAppID
}

// codeSocketLost is the problem record of maild's local socket ending under
// a window (ADR-0049), as every client before this one recorded it.
const codeSocketLost = "bridge.socket_lost"

//go:embed all:frontend/dist
var embedded embed.FS

func main() {
	dist, err := builtUI(embedded)
	// -version prints the build's version and opens no window. It fails on
	// a build without its UI, so a package's build can check what it holds
	// (packaging/flatpak, the manifest's tests).
	if len(os.Args) == 2 && (os.Args[1] == "-version" || os.Args[1] == "--version") {
		if err != nil {
			fmt.Fprintln(os.Stderr, "frostmail-wails:", err)
			os.Exit(1)
		}
		fmt.Println("frostmail-wails", version)
		return
	}
	applyWebKitWorkarounds(os.Getenv, os.Setenv)
	rec := problemrec.New(version, problems.ComponentShell)
	defer rec.RecoverPanic()
	if rec.Err() == nil { // an unreleased build records nothing
		if err := rec.CrashOutput(); err != nil {
			slog.Warn("recording crashes", "err", err)
		}
	}
	if err != nil {
		slog.Error("the embedded UI", "err", err)
		os.Exit(1)
	}
	h := newHost(os.Getenv, func(err error) { rec.Error(codeSocketLost, err) })
	h.launch = openRequest(os.Args[1:])
	app, err := newApp(h, dist, nil)
	if err != nil {
		slog.Error("frostmail", "err", err)
		os.Exit(1)
	}
	if err := app.Run(); err != nil {
		slog.Error("frostmail", "err", err)
		os.Exit(1)
	}
}

// errNoUI is a build of the program without its UI: frontend/dist held no
// built page when the program was compiled. Such a build would show an
// empty window, so it shows none.
var errNoUI = errors.New("this build holds no whole UI: build it first (make wails-ui), then the program")

// pageFiles finds what a built page loads to start: the src of its script
// tags and the href of its link tags, as Vite writes them.
var pageFiles = regexp.MustCompile(`(?is)<(script|link)\b[^>]*?\s(?:src|href)\s*=\s*["']([^"']*)["']`)

// builtUI is the UI the program embeds, the build of frontend/ under
// frontend/dist in embedded: its page, with at least 1 script, and every
// script and stylesheet the page names from the build itself, each a file
// with content. A page whose files are of another build (a stale or a
// partly copied dist) starts nothing in the window, so it is no UI.
func builtUI(embedded fs.FS) (fs.FS, error) {
	dist, err := fs.Sub(embedded, "frontend/dist")
	if err != nil {
		return nil, err
	}
	page, err := fs.ReadFile(dist, "index.html")
	if err != nil || len(page) == 0 {
		return nil, errNoUI
	}
	scripts := 0
	for _, m := range pageFiles.FindAllSubmatch(page, -1) {
		tag, ref := strings.ToLower(string(m[1])), string(m[2])
		// A data: URL holds its own bytes.
		if strings.HasPrefix(strings.ToLower(ref), "data:") {
			continue
		}
		// The app's policy lets the page load from the app alone
		// (assets.go, appCSP), so a file named with a scheme or a host is
		// none the build could hold, and none the window would load.
		if strings.Contains(ref, ":") || strings.HasPrefix(ref, "//") || ref == "" {
			return nil, fmt.Errorf("%w: its page names %q, which is not a file of the build", errNoUI, ref)
		}
		name := strings.TrimPrefix(strings.TrimPrefix(ref, "./"), "/")
		name, _, _ = strings.Cut(name, "?")
		name, _, _ = strings.Cut(name, "#")
		info, err := fs.Stat(dist, name)
		if err != nil || info.IsDir() || info.Size() == 0 {
			return nil, fmt.Errorf("%w: its page names %q, which the build does not hold", errNoUI, ref)
		}
		if tag == "script" {
			scripts++
		}
	}
	if scripts == 0 {
		return nil, fmt.Errorf("%w: its page names no script", errNoUI)
	}
	return dist, nil
}

// newApp makes the app on Wails: the shell's service and the notifications',
// the embedded UI behind the shell's middleware, one instance, and the
// host's stream, tray and main window, with the sink the web views are
// given as their proxy (sink.go). more, when set, changes the options
// first: the live test's hook (live_test.go).
func newApp(h *host, dist fs.FS, more func(*application.Options)) (*application.App, error) {
	notes := notifications.New()
	h.notes = notes
	id, name := desktopIdentity(h.getenv)
	instanceID := id
	if id != devAppID {
		instanceID += instanceSuffix(h.getenv)
	}
	options := application.Options{
		Name:        name,
		Description: "Mail, calendar, contacts and tasks",
		Icon:        icons.Tray(),
		Services: []application.Service{
			application.NewService(&Shell{h: h}),
			application.NewService(notes),
		},
		Assets: application.AssetOptions{
			Handler:    application.AssetFileServerFS(dist),
			Middleware: h.middleware,
		},
		Linux: application.LinuxOptions{
			ApplicationID: instanceID,
			ProgramName:   id,
			// Compose and reminder windows outlive the main window, and the
			// tray keeps the app when the user chose it (ADR-0060): the app
			// decides when the last window's closing ends it (host.closed).
			DisableQuitOnLastWindowClosed: true,
		},
		SingleInstance: &application.SingleInstanceOptions{
			UniqueID:               instanceID,
			OnSecondInstanceLaunch: func(d application.SecondInstanceData) { h.secondLaunch(d.Args) },
		},
		KeyBindings: h.keyBindings(),
		Logger:      slog.Default(),
	}
	// A developer's run loads its pages from a server on this machine
	// (FROSTMAIL_DEV_URL), which the sink would keep out.
	if h.sink == nil && h.getenv("FROSTMAIL_DEV_URL") == "" {
		// With no sink the web views would reach the network, so the app
		// does not start without it (ADR-0071).
		s, err := openSink(nil)
		if err != nil {
			return nil, fmt.Errorf("open the web views' sink: %w", err)
		}
		h.sink = s
	}
	if more != nil {
		more(&options)
	}
	app := application.New(options)
	h.start(app)
	return app, nil
}

// instanceSuffix tells a test's instance from the user's: FROSTMAIL_INSTANCE
// names it, as it did for the clients before this one.
func instanceSuffix(getenv func(string) string) string {
	if name := getenv("FROSTMAIL_INSTANCE"); name != "" {
		return "." + sanitizeID(name)
	}
	return ""
}

// sanitizeID keeps the characters a GTK application id's element may hold.
func sanitizeID(s string) string {
	out := make([]byte, 0, len(s))
	for i := range len(s) {
		c := s[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c == '_':
			out = append(out, c)
		case c >= '0' && c <= '9' && len(out) > 0:
			out = append(out, c)
		}
	}
	if len(out) == 0 {
		return "x"
	}
	return string(out)
}

// applyWebKitWorkarounds selects WebKitGTK's CPU paths when
// FROSTMAIL_WEBKIT_SAFE=1, unless the variables are already set: WebKitGTK
// 2.52 and later has GPU rendering bugs on some AMD (radv) and NVIDIA setups
// (docs/adr/0006-development-environment.md). It runs first in main, before
// GTK reads the environment.
func applyWebKitWorkarounds(getenv func(string) string, setenv func(string, string) error) {
	if getenv("FROSTMAIL_WEBKIT_SAFE") != "1" {
		return
	}
	for _, key := range []string{"WEBKIT_DISABLE_DMABUF_RENDERER", "WEBKIT_SKIA_ENABLE_CPU_RENDERING"} {
		if getenv(key) == "" {
			_ = setenv(key, "1")
		}
	}
}
