//go:build integration && linux

package main

/*
#cgo pkg-config: gtk4 webkitgtk-6.0
#include <gtk/gtk.h>
#include <webkit/webkit.h>

// fm_live_webview is the window's web view, found as native_linux.go finds
// it: Wails packs it in a box.
static WebKitWebView *fm_live_webview(GtkWidget *w) {
	if (w == NULL) return NULL;
	if (WEBKIT_IS_WEB_VIEW(w)) return WEBKIT_WEB_VIEW(w);
	for (GtkWidget *c = gtk_widget_get_first_child(w); c != NULL; c = gtk_widget_get_next_sibling(c)) {
		WebKitWebView *v = fm_live_webview(c);
		if (v != NULL) return v;
	}
	return NULL;
}

// fm_live_developer_extras is WebKit's setting of a window's web view: 1
// when its developer tools are on, 0 when off, -1 with no web view.
static int fm_live_developer_extras(GtkWindow *win) {
	WebKitWebView *view = fm_live_webview(GTK_WIDGET(win));
	if (view == NULL) return -1;
	return webkit_settings_get_enable_developer_extras(webkit_web_view_get_settings(view)) ? 1 : 0;
}
*/
import "C"

import (
	"errors"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// This file is the live tests' own, and no build of the app holds it: cgo
// cannot be in a _test.go file, so the tag keeps it out.

// developerTools reads from a window's web view whether the engine's
// developer tools are on: WebKit's enable-developer-extras, which puts
// "Inspect Element" in every menu of the web view's own.
func developerTools(w application.Window) (on bool, what string, err error) {
	state := C.int(-1)
	application.InvokeSync(func() {
		if win := (*C.GtkWindow)(w.NativeWindow()); win != nil {
			state = C.fm_live_developer_extras(win)
		}
	})
	if state < 0 {
		return false, "", errors.New("the window has no web view")
	}
	return state == 1, "WebKit's enable-developer-extras", nil
}
