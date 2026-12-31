//go:build integration && linux

package main

/*
#cgo pkg-config: gtk4 webkitgtk-6.0
#include <gtk/gtk.h>
#include <stdlib.h>
#include <string.h>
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

// Only the control view has a separate, unproxied session. Loading a URL
// makes WebKit's network process resolve its host, with no lookup in Go.
static WebKitWebView *fm_live_dns_control(const char *url) {
	WebKitNetworkSession *session = webkit_network_session_new_ephemeral();
	webkit_network_session_set_proxy_settings(session, WEBKIT_NETWORK_PROXY_MODE_NO_PROXY, NULL);
	WebKitWebView *view = g_object_new(WEBKIT_TYPE_WEB_VIEW, "network-session", session, NULL);
	g_object_unref(session);
	g_object_ref_sink(view);
	webkit_web_view_load_uri(view, url);
	return view;
}

// fm_live_text_zoom changes text size without changing the viewport width.
static void fm_live_text_zoom(GtkWindow *win, double zoom) {
	WebKitWebView *view = fm_live_webview(GTK_WIDGET(win));
	if (view == NULL) return;
	webkit_settings_set_zoom_text_only(webkit_web_view_get_settings(view), TRUE);
	webkit_web_view_set_zoom_level(view, zoom);
}

// fm_live_menu_open distinguishes a GTK menu from one drawn in the page.
static gboolean fm_live_menu_open(GtkWindow *win) {
	WebKitWebView *view = fm_live_webview(GTK_WIDGET(win));
	if (view == NULL) return FALSE;
	for (GtkWidget *c = gtk_widget_get_first_child(GTK_WIDGET(view)); c != NULL; c = gtk_widget_get_next_sibling(c)) {
		if (GTK_IS_POPOVER_MENU(c) && gtk_widget_get_mapped(c)) return TRUE;
	}
	return FALSE;
}

// Record an actual menu key in the window, including one aimed at the
// sandboxed reader frame. A later GTK-main-thread reading sees the native
// popup (if any) after that event ran through the hidden text view.
static gboolean fm_live_note_menu_key(GtkEventControllerKey *keys, guint key, guint code, GdkModifierType mods, gpointer win) {
	if (key == GDK_KEY_Menu || (key == GDK_KEY_F10 && (mods & GDK_SHIFT_MASK))) {
		g_object_set_data(G_OBJECT(win), "fm-live-menu-key", GUINT_TO_POINTER(key));
	}
	return FALSE;
}

static GtkEventController *fm_live_watch_menu_key(GtkWindow *win) {
	GtkEventController *keys = gtk_event_controller_key_new();
	g_object_set_data(G_OBJECT(win), "fm-live-menu-key", NULL);
	gtk_event_controller_set_propagation_phase(keys, GTK_PHASE_CAPTURE);
	g_signal_connect(keys, "key-pressed", G_CALLBACK(fm_live_note_menu_key), win);
	gtk_widget_add_controller(GTK_WIDGET(win), keys);
	return keys;
}

static gboolean fm_live_menu_key_seen(GtkWindow *win) {
	return g_object_get_data(G_OBJECT(win), "fm-live-menu-key") != NULL;
}

// Find the actual mapped popup, including menus nested below WebKit's
// text view. Look throughout the tree, independently of the workaround.
static gboolean fm_live_popup(GtkWidget *w, GType type, GType parent_type) {
	if (G_TYPE_CHECK_INSTANCE_TYPE(w, type) && gtk_widget_get_mapped(w)) {
		GtkWidget *parent = gtk_widget_get_parent(w);
		if (parent != NULL && G_TYPE_CHECK_INSTANCE_TYPE(parent, parent_type)) return TRUE;
	}
	for (GtkWidget *c = gtk_widget_get_first_child(w); c != NULL; c = gtk_widget_get_next_sibling(c)) {
		if (fm_live_popup(c, type, parent_type)) return TRUE;
	}
	return FALSE;
}

static gboolean fm_live_stray_menu(GtkWindow *win) {
	return fm_live_popup(GTK_WIDGET(win), GTK_TYPE_POPOVER_MENU, GTK_TYPE_TEXT_VIEW);
}

static gboolean fm_live_emoji(GtkWindow *win) {
	return fm_live_popup(GTK_WIDGET(win), GTK_TYPE_EMOJI_CHOOSER, GTK_TYPE_WIDGET);
}

// fm_live_drag_source opens a small window whose whole area drags the given
// types, as another app's would: the bytes alone, with no GDK types.
static GtkWindow *fm_live_drag_source(const char *title, char **mimes, char **data, int n) {
	GdkContentProvider **offers = g_new0(GdkContentProvider *, n);
	for (int i = 0; i < n; i++) {
		GBytes *bytes = g_bytes_new(data[i], strlen(data[i]));
		offers[i] = gdk_content_provider_new_for_bytes(mimes[i], bytes);
		g_bytes_unref(bytes);
	}
	GdkContentProvider *all = gdk_content_provider_new_union(offers, n); // takes the offers
	g_free(offers);
	GtkDragSource *drag = gtk_drag_source_new();
	gtk_drag_source_set_actions(drag, GDK_ACTION_COPY);
	gtk_drag_source_set_content(drag, all);
	g_object_unref(all);
	GtkWidget *area = gtk_label_new("drag");
	gtk_widget_add_controller(area, GTK_EVENT_CONTROLLER(drag));
	GtkWindow *win = GTK_WINDOW(gtk_window_new());
	gtk_window_set_title(win, title);
	gtk_window_set_default_size(win, 200, 200);
	gtk_window_set_child(win, area);
	gtk_window_present(win);
	return win;
}

// Use WebKit's own print pipeline with GTK's Print to File backend, without
// navigating the dialog. Print still dispatches the page's beforeprint event.
static void fm_live_print_failed(WebKitPrintOperation *operation, GError *error, gpointer unused) {
	g_object_set_data_full(G_OBJECT(operation), "fm-print-error", g_strdup(error->message), g_free);
}

static void fm_live_print_finished(WebKitPrintOperation *operation, gpointer unused) {
	g_object_set_data(G_OBJECT(operation), "fm-print-finished", GINT_TO_POINTER(1));
}

static WebKitPrintOperation *fm_live_print(GtkWindow *win, const char *path) {
	WebKitWebView *view = fm_live_webview(GTK_WIDGET(win));
	if (view == NULL) return NULL;
	WebKitPrintOperation *operation = webkit_print_operation_new(view);
	GtkPrintSettings *settings = gtk_print_settings_new();
	gtk_print_settings_set_printer(settings, "Print to File");
	gtk_print_settings_set(settings, GTK_PRINT_SETTINGS_OUTPUT_FILE_FORMAT, "pdf");
	char *uri = g_filename_to_uri(path, NULL, NULL);
	gtk_print_settings_set(settings, GTK_PRINT_SETTINGS_OUTPUT_URI, uri);
	g_free(uri);
	webkit_print_operation_set_print_settings(operation, settings);
	g_object_unref(settings);
	GtkPageSetup *page = gtk_page_setup_new();
	GtkPaperSize *paper = gtk_paper_size_new(GTK_PAPER_NAME_LETTER);
	gtk_page_setup_set_paper_size_and_default_margins(page, paper);
	gtk_page_setup_set_left_margin(page, 1, GTK_UNIT_INCH);
	gtk_page_setup_set_right_margin(page, 1, GTK_UNIT_INCH);
	gtk_paper_size_free(paper);
	webkit_print_operation_set_page_setup(operation, page);
	g_object_unref(page);
	g_signal_connect(operation, "failed", G_CALLBACK(fm_live_print_failed), NULL);
	g_signal_connect(operation, "finished", G_CALLBACK(fm_live_print_finished), NULL);
	webkit_print_operation_print(operation);
	return operation;
}

static gboolean fm_live_print_result(WebKitPrintOperation *operation, const char **error) {
	*error = g_object_get_data(G_OBJECT(operation), "fm-print-error");
	return g_object_get_data(G_OBJECT(operation), "fm-print-finished") != NULL;
}

static void fm_live_close(GtkWindow *win) { gtk_window_destroy(win); }

// fm_live_takes_drops is whether Wails' drop target would take a release
// now: 1 or 0, or -1 with no such target.
static int fm_live_takes_drops(GtkWindow *win) {
	WebKitWebView *view = fm_live_webview(GTK_WIDGET(win));
	if (view == NULL) return -1;
	int takes = -1;
	GListModel *controllers = gtk_widget_observe_controllers(GTK_WIDGET(view));
	for (guint i = 0; i < g_list_model_get_n_items(controllers); i++) {
		GtkEventController *c = g_list_model_get_item(controllers, i);
		if (GTK_IS_DROP_TARGET(c)) takes = gtk_event_controller_get_propagation_phase(c) != GTK_PHASE_NONE;
		g_object_unref(c);
	}
	g_object_unref(controllers);
	return takes;
}
*/
import "C"

import (
	"errors"
	"unsafe"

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

func liveDNSControl(name string) (closeView func()) {
	var view *C.WebKitWebView
	application.InvokeSync(func() {
		url := C.CString("http://" + name + "/")
		defer C.free(unsafe.Pointer(url))
		view = C.fm_live_dns_control(url)
	})
	return func() { application.InvokeSync(func() { C.g_object_unref(C.gpointer(view)) }) }
}

func setLiveTextZoom(w application.Window, zoom float64) {
	application.InvokeSync(func() {
		if win := (*C.GtkWindow)(w.NativeWindow()); win != nil {
			C.fm_live_text_zoom(win, C.double(zoom))
		}
	})
}

func liveMenuOpen(w application.Window) (open bool) {
	application.InvokeSync(func() {
		if win := (*C.GtkWindow)(w.NativeWindow()); win != nil {
			open = C.fm_live_menu_open(win) != 0
		}
	})
	return open
}

// offer is one type a drag source offers, and its bytes.
type offer struct{ mime, data string }

// openDragSource opens a window that drags offers, and returns its close.
func openDragSource(title string, offers []offer) (closeSource func()) {
	var win *C.GtkWindow
	application.InvokeSync(func() {
		ctitle := C.CString(title)
		defer C.free(unsafe.Pointer(ctitle))
		mimes, data := make([]*C.char, len(offers)), make([]*C.char, len(offers))
		for i, o := range offers {
			mimes[i], data[i] = C.CString(o.mime), C.CString(o.data)
			defer C.free(unsafe.Pointer(mimes[i]))
			defer C.free(unsafe.Pointer(data[i]))
		}
		win = C.fm_live_drag_source(ctitle, &mimes[0], &data[0], C.int(len(offers)))
	})
	return func() { application.InvokeSync(func() { C.fm_live_close(win) }) }
}

// takesDrops reports whether Wails' drop target would take a release over
// the window now, rather than the page.
func takesDrops(w application.Window) bool {
	takes := C.int(-1)
	application.InvokeSync(func() {
		if win := (*C.GtkWindow)(w.NativeWindow()); win != nil {
			takes = C.fm_live_takes_drops(win)
		}
	})
	return takes == 1
}

// watchLiveMenuKey observes the real key on GTK's main thread without
// changing its dispatch. The test removes the observer after each trial.
func watchLiveMenuKey(w application.Window) (seen func() bool, stop func()) {
	var win *C.GtkWindow
	var keys *C.GtkEventController
	application.InvokeSync(func() {
		win = (*C.GtkWindow)(w.NativeWindow())
		keys = C.fm_live_watch_menu_key(win)
	})
	return func() (seen bool) {
			application.InvokeSync(func() { seen = C.fm_live_menu_key_seen(win) != 0 })
			return
		}, func() {
			application.InvokeSync(func() {
				C.gtk_widget_remove_controller((*C.GtkWidget)(unsafe.Pointer(win)), keys)
			})
		}
}

func liveStrayMenu(w application.Window) (open bool) {
	application.InvokeSync(func() {
		open = C.fm_live_stray_menu((*C.GtkWindow)(w.NativeWindow())) != 0
	})
	return
}

func liveEmoji(w application.Window) (open bool) {
	application.InvokeSync(func() {
		open = C.fm_live_emoji((*C.GtkWindow)(w.NativeWindow())) != 0
	})
	return
}

// printLivePDF begins a real print and returns the completion probe and release.
func printLivePDF(w application.Window, path string) (func() (bool, error), func(), error) {
	var operation *C.WebKitPrintOperation
	cpath := C.CString(path)
	defer C.free(unsafe.Pointer(cpath))
	application.InvokeSync(func() {
		operation = C.fm_live_print((*C.GtkWindow)(w.NativeWindow()), cpath)
	})
	if operation == nil {
		return nil, nil, errors.New("the window has no web view to print")
	}
	return func() (done bool, err error) {
		application.InvokeSync(func() {
			var message *C.char
			done = C.fm_live_print_result(operation, &message) != 0
			if message != nil {
				err = errors.New(C.GoString(message))
			}
		})
		return
	}, func() { application.InvokeSync(func() { C.g_object_unref(C.gpointer(operation)) }) }, nil
}
