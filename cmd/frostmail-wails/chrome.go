package main

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/godbus/dbus/v5"
)

// Chrome is how the desktop draws a window's frame and colors, as far as
// the page's own title bars follow it: which window buttons a title bar
// has and on which side, the desktop's accent color, and whether it is
// dark.
type Chrome struct {
	// Left and Right are the window buttons at each end of a title bar, in
	// order: "minimize", "maximize" and "close". GNOME's default has close
	// alone, at the right.
	Left  []string `json:"left"`
	Right []string `json:"right"`
	// Accent is the desktop's accent color as "#rrggbb", or "" when the
	// desktop names none: the app then keeps its own.
	Accent string `json:"accent"`
	Dark   bool   `json:"dark"`
	// DoubleClick is what a double click on a title bar does:
	// "toggle-maximize", "minimize" or "none".
	DoubleClick string `json:"doubleClick"`
}

// defaultLayout is the decoration layout when the desktop names none: the
// three buttons at the right, as most Linux desktops draw them.
const defaultLayout = "menu:minimize,maximize,close"

// buttons reads GTK's decoration layout, "left:right" with names separated
// by commas, into the window buttons of each side. Names that are no window
// button (icon, menu, appmenu, spacer) are left out, and so is a button
// named twice.
func buttons(layout string) (left, right []string) {
	if strings.TrimSpace(layout) == "" {
		layout = defaultLayout
	}
	l, r, _ := strings.Cut(layout, ":")
	seen := map[string]bool{}
	side := func(names string) []string {
		out := []string{}
		for _, name := range strings.Split(names, ",") {
			name = strings.TrimSpace(name)
			if (name == "minimize" || name == "maximize" || name == "close") && !seen[name] {
				seen[name] = true
				out = append(out, name)
			}
		}
		return out
	}
	return side(l), side(r)
}

// doubleClick reads GTK's title bar double click action into the three the
// page knows.
func doubleClick(action string) string {
	switch strings.TrimSpace(action) {
	case "", "toggle-maximize", "toggle-maximize-horizontally", "toggle-maximize-vertically":
		return "toggle-maximize"
	case "minimize", "lower":
		return "minimize"
	}
	return "none"
}

// chrome reads the desktop's frame and colors now.
func (h *host) chrome() Chrome {
	layout, action := decorationSettings()
	left, right := buttons(layout)
	return Chrome{Left: left, Right: right, Accent: h.accent(), Dark: h.app.Env.IsDarkMode(), DoubleClick: doubleClick(action)}
}

// portalAccent asks the settings portal for the desktop's accent color
// (org.freedesktop.appearance accent-color: red, green and blue from 0 to
// 1). A desktop with no portal, or none set, gives "".
func portalAccent() string {
	bus, err := dbus.SessionBus()
	if err != nil {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	var v dbus.Variant
	obj := bus.Object("org.freedesktop.portal.Desktop", "/org/freedesktop/portal/desktop")
	if err := obj.CallWithContext(ctx, "org.freedesktop.portal.Settings.ReadOne", 0, "org.freedesktop.appearance", "accent-color").Store(&v); err != nil {
		return ""
	}
	return accentHex(v.Value())
}

// accentHex is the portal's accent color as "#rrggbb"; "" for a value that
// is no color, which is how the portal says none is set.
func accentHex(value any) string {
	for {
		inner, ok := value.(dbus.Variant)
		if !ok {
			break
		}
		value = inner.Value()
	}
	var rgb []float64
	switch c := value.(type) {
	case []float64:
		rgb = c
	case []any:
		for _, part := range c {
			f, ok := part.(float64)
			if !ok {
				return ""
			}
			rgb = append(rgb, f)
		}
	}
	if len(rgb) != 3 {
		return ""
	}
	var out [3]int
	for i, f := range rgb {
		if f < 0 || f > 1 {
			return ""
		}
		out[i] = int(f*255 + 0.5)
	}
	return fmt.Sprintf("#%02x%02x%02x", out[0], out[1], out[2])
}

// rgbHex is a color written "rgb(r,g,b)", as Wails reads Windows' accent,
// as "#rrggbb"; "" for anything else.
func rgbHex(rgb string) string {
	inner, ok := strings.CutPrefix(strings.TrimSpace(rgb), "rgb(")
	if !ok {
		return ""
	}
	inner, ok = strings.CutSuffix(inner, ")")
	if !ok {
		return ""
	}
	parts := strings.Split(inner, ",")
	if len(parts) != 3 {
		return ""
	}
	var out [3]int
	for i, part := range parts {
		n, err := strconv.Atoi(strings.TrimSpace(part))
		if err != nil || n < 0 || n > 255 {
			return ""
		}
		out[i] = n
	}
	return fmt.Sprintf("#%02x%02x%02x", out[0], out[1], out[2])
}

// fitWorkArea is a window's first size, in the units Wails takes (pixels
// at 96 DPI), made no larger than a work area given in pixels at dpi.
func fitWorkArea(width, height, areaWidth, areaHeight, dpi int) (int, int) {
	if dpi <= 0 || areaWidth <= 0 || areaHeight <= 0 {
		return width, height
	}
	return min(width, areaWidth*96/dpi), min(height, areaHeight*96/dpi)
}

// MenuEntry is one row of a menu the page asks the desktop to show
// (frontend/src/shell/ContextMenu.tsx): an item, a separator, or a submenu.
type MenuEntry struct {
	Kind     string      `json:"kind"`
	ID       string      `json:"id"`
	Label    string      `json:"label"`
	Checked  *bool       `json:"checked"`
	Disabled bool        `json:"disabled"`
	Items    []MenuEntry `json:"items"`
}

// maxMenuRows bounds a menu a page may ask for, with its submenus.
const maxMenuRows = 500

// countRows counts a menu's rows through its submenus.
func countRows(items []MenuEntry) int {
	n := len(items)
	for _, item := range items {
		n += countRows(item.Items)
	}
	return n
}

// spellLanguages are the spelling languages for the system's locale names,
// as g_get_language_names gives them, most preferred first: each name
// without its encoding (.UTF-8) or modifier (@euro), without C and POSIX,
// and once only, in the order given; en_US when none is left.
func spellLanguages(names []string) []string {
	out := []string{}
	for _, name := range names {
		name, _, _ = strings.Cut(name, ".")
		name, _, _ = strings.Cut(name, "@")
		valid := name != ""
		for _, c := range name {
			if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '-') {
				valid = false
			}
		}
		if !valid || name == "C" || name == "POSIX" {
			continue
		}
		dup := false
		for _, have := range out {
			dup = dup || have == name
		}
		if !dup {
			out = append(out, name)
		}
	}
	if len(out) == 0 {
		out = append(out, "en_US")
	}
	return out
}

// navigation is what a page asked the web view to load.
type navigation struct {
	URL string
	// NewWindow says the page asked for a new window: a link of the
	// reader's message frame, whose links all target one (ADR-0036).
	NewWindow bool
	// Gesture says the user's own press asked.
	Gesture bool
}

// allowRequest reports whether a web view may send a request for u: the
// app's own pages and files, and what never leaves the program. Where the
// platform lets the shell answer each request (native_windows.go), any
// other is refused before it is sent.
func allowRequest(u, devOrigin string) bool {
	if strings.HasPrefix(u, "data:") || strings.HasPrefix(u, "blob:") {
		return true
	}
	return allowNavigation(navigation{URL: u}, devOrigin)
}

// allowNavigation reports whether a web view may load what a page asked.
// Only the app itself loads in a window: its own origin and the empty
// pages a frame starts as. Nothing ever makes a window; devOrigin, when set,
// is the development server's origin (FROSTMAIL_DEV_URL).
func allowNavigation(n navigation, devOrigin string) bool {
	if n.NewWindow {
		return false
	}
	u := n.URL
	switch {
	case u == "about:blank", u == "about:srcdoc":
		return true
	case strings.HasPrefix(u, "wails://localhost/"), u == "wails://localhost":
		return true
	case strings.HasPrefix(u, "http://wails.localhost/"), u == "http://wails.localhost":
		return true
	case devOrigin != "" && (u == devOrigin || strings.HasPrefix(u, devOrigin+"/")):
		return true
	}
	return false
}

// menuItem is an item of a web view's own menu: the name WebView2 gives
// its kind of command, which no language changes, or a separator.
type menuItem struct {
	name      string
	separator bool
}

// menuKept says whether a command of WebView2's own menu is one a text
// field of a mail app has: editing, and the spelling of the word under
// the pointer. WebView2 names its commands; one it adds later has a name
// this does not know, and is left out.
func menuKept(name string) bool {
	switch name {
	case "undo", "redo", "cut", "copy", "paste", "pasteAndMatchStyle", "selectAll", "spellcheck":
		return true
	}
	return false
}

// menuKeeps says which items of a web view's own menu stay: the commands
// menuKept names, and a separator only between 2 of them.
func menuKeeps(items []menuItem) []bool {
	keep := make([]bool, len(items))
	last := -1 // the last item kept, to drop a separator that ends the menu
	for i, item := range items {
		switch {
		case item.separator:
			// Kept after a command, until the next kept item shows it
			// is between 2.
			keep[i] = last >= 0 && !items[last].separator
		case menuKept(item.name):
			keep[i] = true
		}
		if keep[i] {
			last = i
		}
	}
	if last >= 0 && items[last].separator {
		keep[last] = false
	}
	return keep
}

// menuNames writes a menu for the log: its items' names, "-" for a
// separator.
func menuNames(items []menuItem) []string {
	names := make([]string, len(items))
	for i, item := range items {
		names[i] = item.name
		if item.separator {
			names[i] = "-"
		}
	}
	return names
}
