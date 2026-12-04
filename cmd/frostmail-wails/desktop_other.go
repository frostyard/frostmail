//go:build !windows

package main

import "github.com/wailsapp/wails/v3/pkg/application"

// What a desktop gives the app beside a window's native side is Windows'
// own (desktop_windows.go). Elsewhere the app's options are as newApp
// makes them, the accent is the settings portal's, the launcher shows the
// count (internal/desktop/launcher), and the desktop places the windows.

// mainLeastWidth is the least width of the main window.
const mainLeastWidth = mainMinWidth

func (h *host) desktopOptions(*application.Options) {}

func (h *host) accent() string { return portalAccent() }

func (h *host) taskbarCount(int64) {}

func (h *host) fitScreen(width, height int) (int, int) { return width, height }
