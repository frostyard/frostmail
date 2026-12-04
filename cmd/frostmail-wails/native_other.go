//go:build !linux && !windows

package main

import (
	"context"
	"errors"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// The native side of a window is GTK's and WebKitGTK's on Linux
// (native_linux.go) and WebView2's on Windows (native_windows.go).
// Elsewhere the window keeps what Wails gives it.

type menus struct{}

func (h *host) prepareWindow(application.Window, string) {}

func (h *host) watchWindow(application.Window, string) {}

func (h *host) webViewOptions(*application.Options) {}

func (h *host) setTitle(w application.Window, title string) { w.SetTitle(title) }

func (h *host) windowMenu(application.Window) {}

func (h *host) printPage(application.Window) (bool, error) { return false, nil }

func (h *host) windowSize(w application.Window) (width, height int) { return w.Size() }

func (h *host) popupMenu(context.Context, application.Window, []MenuEntry, int, int) (string, error) {
	return "", errors.New("the desktop's menus are GTK's")
}

func decorationSettings() (layout, doubleClick string) { return "", "" }
