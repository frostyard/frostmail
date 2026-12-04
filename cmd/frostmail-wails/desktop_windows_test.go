//go:build windows

package main

import (
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"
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
