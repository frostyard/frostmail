//go:build windows

package main

import (
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/w32"
)

// The app's options on Windows: the app ends by its own rule, WebView2's
// data is under the local folder, and the app keeps its name. A test's
// instance has another name, so Wails' notification service registers it
// apart from the app, and a data folder of its own.
func TestDesktopOptions(t *testing.T) {
	env := map[string]string{"LOCALAPPDATA": `C:\Users\ann\AppData\Local`}
	h := newHost(func(k string) string { return env[k] }, nil)
	o := application.Options{Name: "Frostmail"}
	h.desktopOptions(&o)
	if !o.Windows.DisableQuitOnLastWindowClosed {
		t.Error("Wails would end the app with its last window, before the app's own rule")
	}
	if got, want := o.Windows.WebviewUserDataPath, `C:\Users\ann\AppData\Local\Frostmail\WebView2`; got != want {
		t.Errorf("WebView2's data is at %q, want %q", got, want)
	}
	if o.Name != "Frostmail" {
		t.Errorf("the app's name is %q", o.Name)
	}

	env["FROSTMAIL_INSTANCE"] = "live42"
	o = application.Options{Name: "Frostmail"}
	h.desktopOptions(&o)
	if o.Name == "Frostmail" || o.Name != testAppName {
		t.Errorf("a test's instance is named %q, want %q: it would register under the app's name", o.Name, testAppName)
	}
	if got, want := o.Windows.WebviewUserDataPath, `C:\Users\ann\AppData\Local\Frostmail.live42\WebView2`; got != want {
		t.Errorf("a test's WebView2 data is at %q, want %q", got, want)
	}

	// With no local folder named, Wails' default stays.
	delete(env, "LOCALAPPDATA")
	o = application.Options{Name: "Frostmail"}
	h.desktopOptions(&o)
	if o.Windows.WebviewUserDataPath != "" {
		t.Errorf("WebView2's data is at %q with no local folder", o.Windows.WebviewUserDataPath)
	}
}

// An interface's id is laid out as COM reads it: the one written by hand
// for ICoreWebView2_2 is the same bytes.
func TestGUID(t *testing.T) {
	if got := guid("9E8F0CF8-E670-4B5E-B2BC-73E061E3184C"); got != iidWebView2 {
		t.Errorf("guid gives % x, want % x", got, iidWebView2)
	}
}

// A maximized window is restored, and not moved, sized or maximized; one
// that is not has nothing to restore. Both are minimized and closed.
func TestSystemMenuState(t *testing.T) {
	for _, maximized := range []bool{false, true} {
		state := systemMenuState(maximized)
		for command, want := range map[uint32]bool{
			w32.SC_RESTORE: maximized, w32.SC_MOVE: !maximized, w32.SC_SIZE: !maximized,
			w32.SC_MAXIMIZE: !maximized, w32.SC_MINIMIZE: true, w32.SC_CLOSE: true,
		} {
			if on, known := state[command]; !known || on != want {
				t.Errorf("maximized %v: command %#x is %v (known %v), want %v", maximized, command, on, known, want)
			}
		}
	}
}

// The program carries its icon (packaging/windows/frostmail.rc, which make
// wails-syso compiles into the .syso beside this file): Windows shows a
// program's own icon on its taskbar button, its Start menu shortcut and in
// Settings > Apps, and a generic one for a program with none. The test
// program links the same .syso, and loads the icon from itself.
func TestTheProgramCarriesItsIcon(t *testing.T) {
	icon := w32.LoadIconWithResourceID(w32.GetModuleHandle(""), 1)
	if icon == 0 {
		t.Fatal("the program has no icon resource 1: Windows would show its generic icon for the app")
	}
}
