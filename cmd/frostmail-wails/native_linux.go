//go:build linux

package main

/*
#cgo pkg-config: gtk4 webkitgtk-6.0
#include <gtk/gtk.h>
#include <webkit/webkit.h>
#include <stdint.h>
#include <stdlib.h>
#include <string.h>

extern gboolean frostmailDecidePolicy(uintptr_t handle, int newWindow, char *uri, gboolean gesture);
extern void frostmailMenuChosen(uintptr_t token, char *id);
extern void frostmailMenuClosed(uintptr_t token);
extern void frostmailDoublePress(uintptr_t handle, double x, double y);

// fm_find_webview is the window's web view: Wails packs it in a box.
static WebKitWebView *fm_find_webview(GtkWidget *w) {
	if (w == NULL) return NULL;
	if (WEBKIT_IS_WEB_VIEW(w)) return WEBKIT_WEB_VIEW(w);
	for (GtkWidget *c = gtk_widget_get_first_child(w); c != NULL; c = gtk_widget_get_next_sibling(c)) {
		WebKitWebView *v = fm_find_webview(c);
		if (v != NULL) return v;
	}
	return NULL;
}

static gboolean fm_on_decide_policy(WebKitWebView *v, WebKitPolicyDecision *d, WebKitPolicyDecisionType type, gpointer data) {
	if (type != WEBKIT_POLICY_DECISION_TYPE_NAVIGATION_ACTION && type != WEBKIT_POLICY_DECISION_TYPE_NEW_WINDOW_ACTION) {
		return FALSE;
	}
	WebKitNavigationAction *a = webkit_navigation_policy_decision_get_navigation_action(WEBKIT_NAVIGATION_POLICY_DECISION(d));
	WebKitURIRequest *req = webkit_navigation_action_get_request(a);
	const char *uri = req != NULL ? webkit_uri_request_get_uri(req) : "";
	gboolean allow = frostmailDecidePolicy((uintptr_t)data, type == WEBKIT_POLICY_DECISION_TYPE_NEW_WINDOW_ACTION,
		(char *)(uri != NULL ? uri : ""), webkit_navigation_action_is_user_gesture(a));
	if (allow) return FALSE;
	webkit_policy_decision_ignore(d);
	return TRUE;
}

// A page that asks for a window gets none: the request is handed on as a
// link to open, and the view answers NULL.
static GtkWidget *fm_on_create(WebKitWebView *v, WebKitNavigationAction *a, gpointer data) {
	WebKitURIRequest *req = webkit_navigation_action_get_request(a);
	const char *uri = req != NULL ? webkit_uri_request_get_uri(req) : "";
	frostmailDecidePolicy((uintptr_t)data, 1, (char *)(uri != NULL ? uri : ""), webkit_navigation_action_is_user_gesture(a));
	return NULL;
}

// FmPress is a window's last primary press, to tell a double press.
typedef struct {
	gint64 at;
	double x, y;
} FmPress;

// The window keeps its last button press, for fm_window_menu, and tells a
// double press of the primary button: a press on a title bar starts the
// window's move, after which the page hears no double click of its own.
static void fm_on_pressed(GtkGestureClick *gesture, int n, double x, double y, gpointer data) {
	GdkEvent *event = gtk_event_controller_get_current_event(GTK_EVENT_CONTROLLER(gesture));
	if (event == NULL) return;
	g_object_set_data_full(G_OBJECT(data), "fm-last-press", gdk_event_ref(event), (GDestroyNotify)gdk_event_unref);
	if (gtk_gesture_single_get_current_button(GTK_GESTURE_SINGLE(gesture)) != GDK_BUTTON_PRIMARY) return;
	FmPress *last = g_object_get_data(G_OBJECT(data), "fm-press");
	if (last == NULL) {
		last = g_new0(FmPress, 1);
		g_object_set_data_full(G_OBJECT(data), "fm-press", last, g_free);
	}
	int limit = 400;
	GtkSettings *settings = gtk_settings_get_default();
	if (settings != NULL) g_object_get(settings, "gtk-double-click-time", &limit, NULL);
	gint64 now = g_get_monotonic_time();
	double dx = x - last->x, dy = y - last->y;
	if (last->at != 0 && now - last->at <= (gint64)limit * 1000 && dx * dx + dy * dy <= 64) {
		last->at = 0;
		frostmailDoublePress((uintptr_t)g_object_get_data(G_OBJECT(data), "fm-handle"), x, y);
		return;
	}
	last->at = now;
	last->x = x;
	last->y = y;
}

// fm_has_paths reports whether every entry of a dragged list is a file with
// a local path, the only entries Wails can hand on.
static gboolean fm_has_paths(const GValue *value) {
	if (value == NULL || !G_VALUE_HOLDS(value, GDK_TYPE_FILE_LIST)) return FALSE;
	GSList *files = g_value_get_boxed(value);
	for (GSList *f = files; f != NULL; f = f->next) {
		char *path = g_file_get_path(G_FILE(f->data));
		if (path == NULL) return FALSE;
		g_free(path);
	}
	return files != NULL;
}

// fm_take_drop says whose a release is: Wails' target takes it in the
// capture phase; with no phase, it reaches WebKit's own target.
static void fm_take_drop(GtkDropTarget *target, gboolean take) {
	gtk_event_controller_set_propagation_phase(GTK_EVENT_CONTROLLER(target), take ? GTK_PHASE_CAPTURE : GTK_PHASE_NONE);
}

static void fm_on_drag_read(GObject *source, GAsyncResult *result, gpointer data) {
	GdkDrop *drop = GDK_DROP(source);
	GtkDropTarget *target = data;
	const GValue *value = gdk_drop_read_value_finish(drop, result, NULL);
	// The answer may come after the drag has left, or another has begun.
	if (gtk_drop_target_get_current_drop(target) == drop) fm_take_drop(target, fm_has_paths(value));
	g_object_unref(target);
}

// Wails' target accepts every drag that offers text/uri-list, and a web
// link offers it too. What the list holds is known only once it is read,
// so it is read while the drag is over the window. Until then a drag that
// offers the file transfer portal's types is taken as files, and any other
// is WebKit's, so a link released early still reaches the page.
static void fm_on_drag(GtkDropTarget *target, GParamSpec *pspec, gpointer data) {
	GdkDrop *drop = gtk_drop_target_get_current_drop(target);
	if (drop == NULL) return;
	GdkContentFormats *formats = gdk_drop_get_formats(drop);
	fm_take_drop(target, gdk_content_formats_contain_mime_type(formats, "application/vnd.portal.filetransfer") ||
		gdk_content_formats_contain_mime_type(formats, "application/vnd.portal.files"));
	gdk_drop_read_value_async(drop, GDK_TYPE_FILE_LIST, G_PRIORITY_DEFAULT, NULL, fm_on_drag_read, g_object_ref(target));
}

// fm_drop_target is the target Wails adds to the web view of a window with
// EnableFileDrop, or NULL. WebKit's own is a GtkDropTargetAsync.
static GtkDropTarget *fm_drop_target(GtkWidget *view) {
	GListModel *controllers = gtk_widget_observe_controllers(view);
	GtkDropTarget *target = NULL;
	for (guint i = 0; target == NULL && i < g_list_model_get_n_items(controllers); i++) {
		GtkEventController *c = g_list_model_get_item(controllers, i);
		if (GTK_IS_DROP_TARGET(c)) target = GTK_DROP_TARGET(c);
		g_object_unref(c); // the view still holds it
	}
	g_object_unref(controllers);
	return target;
}

// WebKitGTK 6.0 forwards keys through an internal GtkTextView to translate
// GTK editing shortcuts. That view's own Shift+F10/Menu binding can open a
// second, generic menu and take focus before the page sees the key. Disable
// only its popup action, not the key forwarding or the web view's menus.
// If WebKit no longer has this one direct GtkTextView child, leave it alone.
static void fm_disable_translator_popup(WebKitWebView *view) {
	GtkWidget *translator = NULL;
	for (GtkWidget *c = gtk_widget_get_first_child(GTK_WIDGET(view)); c != NULL; c = gtk_widget_get_next_sibling(c)) {
		if (G_OBJECT_TYPE(c) != GTK_TYPE_TEXT_VIEW) continue;
		if (translator != NULL) return;
		translator = c;
	}
	if (translator != NULL) gtk_widget_action_set_enabled(translator, "menu.popup", FALSE);
}

// fm_prepare sets a window's native side once: the navigation policy, the
// web view's proxy, the spelling languages, which drags Wails' file drop
// target leaves to the page, the title, and a client-side frame with no
// title bar (csd), so the desktop still draws the window's shadow and
// resize border around a window whose title bar is the page's own toolbar.
static gboolean fm_prepare(GtkWindow *win, uintptr_t handle, const char *title, char **languages, gboolean csd, const char *proxy) {
	WebKitWebView *view = fm_find_webview(GTK_WIDGET(win));
	if (view == NULL) return FALSE;
	fm_disable_translator_popup(view);
	// The sink is the proxy for every address (sink.go): no host is left
	// out, so loopback addresses go to it too. A web view always has a
	// network session.
	if (proxy != NULL) {
		WebKitNetworkProxySettings *settings = webkit_network_proxy_settings_new(proxy, NULL);
		webkit_network_session_set_proxy_settings(webkit_web_view_get_network_session(view), WEBKIT_NETWORK_PROXY_MODE_CUSTOM, settings);
		webkit_network_proxy_settings_free(settings);
	}
	g_signal_connect(view, "decide-policy", G_CALLBACK(fm_on_decide_policy), (gpointer)handle);
	g_signal_connect(view, "create", G_CALLBACK(fm_on_create), (gpointer)handle);
	WebKitWebContext *context = webkit_web_view_get_context(view);
	if (context != NULL) {
		webkit_web_context_set_spell_checking_languages(context, (const gchar *const *)languages);
		webkit_web_context_set_spell_checking_enabled(context, TRUE);
	}
	GtkDropTarget *drops = fm_drop_target(GTK_WIDGET(view));
	if (drops != NULL) g_signal_connect(drops, "notify::current-drop", G_CALLBACK(fm_on_drag), NULL);
	gtk_window_set_title(win, title);
	g_object_set_data(G_OBJECT(win), "fm-handle", (gpointer)handle);
	GtkGesture *click = gtk_gesture_click_new();
	gtk_gesture_single_set_button(GTK_GESTURE_SINGLE(click), 0);
	gtk_event_controller_set_propagation_phase(GTK_EVENT_CONTROLLER(click), GTK_PHASE_CAPTURE);
	g_signal_connect(click, "pressed", G_CALLBACK(fm_on_pressed), win);
	gtk_widget_add_controller(GTK_WIDGET(view), GTK_EVENT_CONTROLLER(click));
	if (csd) {
		GtkWidget *bar = gtk_box_new(GTK_ORIENTATION_HORIZONTAL, 0);
		gtk_widget_set_visible(bar, FALSE);
		gtk_window_set_titlebar(win, bar);
		gtk_window_set_decorated(win, TRUE);
	}
	return TRUE;
}

static void fm_set_title(GtkWindow *win, const char *title) { gtk_window_set_title(win, title); }

// fm_default_size is the size GTK would open the window at again: it
// follows the user's resizing, and stays the size before a maximize. It
// is the measure gtk_window_set_default_size takes, frame and all, which
// the widget's own width is not when the frame has a border.
static void fm_default_size(GtkWindow *win, int *width, int *height) {
	gtk_window_get_default_size(win, width, height);
}

// fm_window_menu shows the compositor's window menu for the window's last
// button press, which the menu's request must carry: the page asks for it on
// the right click that press began.
static void fm_window_menu(GtkWindow *win) {
	GdkSurface *surface = gtk_native_get_surface(GTK_NATIVE(win));
	GdkEvent *press = g_object_get_data(G_OBJECT(win), "fm-last-press");
	if (surface == NULL || press == NULL || !GDK_IS_TOPLEVEL(surface)) return;
	gdk_toplevel_show_window_menu(GDK_TOPLEVEL(surface), press);
}

static char *fm_setting(const char *name) {
	GtkSettings *settings = gtk_settings_get_default();
	if (settings == NULL) return NULL;
	char *value = NULL;
	g_object_get(settings, name, &value, NULL);
	return value;
}

static char **fm_language_names(void) { return g_strdupv((gchar **)g_get_language_names()); }

// A menu at a point of the window: a GtkPopoverMenu of a GMenu whose items
// are actions of a group of its own, so a menu is the desktop's own, with
// its theme, keys and placement.
typedef struct {
	uintptr_t token;
	GSimpleActionGroup *group;
	GtkWidget *popover;
} FmMenu;

static void fm_menu_activate(GSimpleAction *action, GVariant *parameter, gpointer data) {
	FmMenu *m = data;
	const char *id = g_object_get_data(G_OBJECT(action), "fm-id");
	frostmailMenuChosen(m->token, (char *)(id != NULL ? id : ""));
}

static gboolean fm_menu_free(gpointer data) {
	FmMenu *m = data;
	gtk_widget_unparent(m->popover);
	g_object_unref(m->group);
	g_free(m);
	return G_SOURCE_REMOVE;
}

// The popover closes before a chosen item's action runs, so the close is
// told one turn of the loop later: a choice always comes first.
static gboolean fm_menu_closed_later(gpointer data) {
	FmMenu *m = data;
	frostmailMenuClosed(m->token);
	g_idle_add(fm_menu_free, m);
	return G_SOURCE_REMOVE;
}

static void fm_menu_closed(GtkPopover *popover, gpointer data) { g_timeout_add(50, fm_menu_closed_later, data); }

static FmMenu *fm_menu_new(uintptr_t token) {
	FmMenu *m = g_new0(FmMenu, 1);
	m->token = token;
	m->group = g_simple_action_group_new();
	return m;
}

// fm_menu_item adds one action and its item. checked is -1 for a plain
// item, else 0 or 1 for a check item.
static void fm_menu_item(FmMenu *m, GMenu *menu, int index, const char *id, const char *label, int checked, gboolean disabled) {
	char name[32];
	g_snprintf(name, sizeof name, "i%d", index);
	GSimpleAction *action = checked < 0
		? g_simple_action_new(name, NULL)
		: g_simple_action_new_stateful(name, NULL, g_variant_new_boolean(checked == 1));
	g_object_set_data_full(G_OBJECT(action), "fm-id", g_strdup(id), g_free);
	g_simple_action_set_enabled(action, !disabled);
	g_signal_connect(action, "activate", G_CALLBACK(fm_menu_activate), m);
	g_action_map_add_action(G_ACTION_MAP(m->group), G_ACTION(action));
	g_object_unref(action);
	char detailed[48];
	g_snprintf(detailed, sizeof detailed, "fm.%s", name);
	g_menu_append(menu, label, detailed);
}

static void fm_menu_popup(FmMenu *m, GtkWindow *win, GMenu *model, int x, int y) {
	WebKitWebView *view = fm_find_webview(GTK_WIDGET(win));
	GtkWidget *parent = view != NULL ? GTK_WIDGET(view) : GTK_WIDGET(win);
	m->popover = gtk_popover_menu_new_from_model(G_MENU_MODEL(model));
	gtk_widget_set_parent(m->popover, parent);
	gtk_widget_insert_action_group(m->popover, "fm", G_ACTION_GROUP(m->group));
	gtk_popover_set_has_arrow(GTK_POPOVER(m->popover), FALSE);
	gtk_popover_set_position(GTK_POPOVER(m->popover), GTK_POS_BOTTOM);
	gtk_widget_set_halign(m->popover, GTK_ALIGN_START);
	GdkRectangle at = { .x = x, .y = y, .width = 1, .height = 1 };
	gtk_popover_set_pointing_to(GTK_POPOVER(m->popover), &at);
	g_signal_connect(m->popover, "closed", G_CALLBACK(fm_menu_closed), m);
	gtk_popover_popup(GTK_POPOVER(m->popover));
}
*/
import "C"

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"unsafe"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// menus are the native menus that are open, by token: each waits for the
// item chosen, or for its close.
type menus struct {
	mu   sync.Mutex
	next uintptr
	open map[uintptr]chan string
}

// native is the host the web views' signals reach: one app, one host.
var native struct {
	mu   sync.Mutex
	host *host
}

// prepareWindow sets a window's native side (fm_prepare). FROSTMAIL_CSD=0
// leaves the window with no frame at all, for a desktop whose client-side
// frame misbehaves.
func (h *host) prepareWindow(w application.Window, title string) {
	native.mu.Lock()
	native.host = h
	native.mu.Unlock()
	csd := h.getenv("FROSTMAIL_CSD") != "0"
	application.InvokeSync(func() {
		win := (*C.GtkWindow)(w.NativeWindow())
		if win == nil {
			return
		}
		ctitle := C.CString(title)
		defer C.free(unsafe.Pointer(ctitle))
		names := C.fm_language_names()
		defer C.g_strfreev(names)
		var system []string
		for p := names; *p != nil; p = (**C.char)(unsafe.Add(unsafe.Pointer(p), unsafe.Sizeof(*p))) {
			system = append(system, C.GoString(*p))
		}
		langs := spellLanguages(system)
		clangs := make([]*C.char, len(langs)+1)
		for i, l := range langs {
			clangs[i] = C.CString(l)
		}
		defer func() {
			for _, l := range clangs {
				C.free(unsafe.Pointer(l))
			}
		}()
		var proxy *C.char
		if h.sink != nil {
			proxy = C.CString(h.sink.proxy())
			defer C.free(unsafe.Pointer(proxy))
		}
		if C.fm_prepare(win, C.uintptr_t(w.ID()), ctitle, &clangs[0], gbool(csd), proxy) == 0 {
			h.app.Logger.Warn("the window has no web view to prepare", "window", w.Name())
		}
	})
}

func gbool(b bool) C.gboolean {
	if b {
		return 1
	}
	return 0
}

// setTitle names a window for the desktop's window list. Wails sets no
// title on a window without a frame, so GTK is told directly.
func (h *host) setTitle(w application.Window, title string) {
	application.InvokeSync(func() {
		win := (*C.GtkWindow)(w.NativeWindow())
		if win == nil {
			return
		}
		ctitle := C.CString(title)
		defer C.free(unsafe.Pointer(ctitle))
		C.fm_set_title(win, ctitle)
	})
}

// windowSize is the size the window opens at again (fm_default_size).
func (h *host) windowSize(w application.Window) (width, height int) {
	application.InvokeSync(func() {
		win := (*C.GtkWindow)(w.NativeWindow())
		if win == nil {
			return
		}
		var cw, ch C.int
		C.fm_default_size(win, &cw, &ch)
		width, height = int(cw), int(ch)
	})
	return width, height
}

// printPage leaves printing to the page: WebKitGTK's window.print shows
// GTK's print dialog, which prints nothing of a browser's.
func (h *host) printPage(application.Window) (bool, error) { return false, nil }

// windowMenu shows the compositor's window menu where the window was last
// pressed.
func (h *host) windowMenu(w application.Window) {
	application.InvokeSync(func() {
		if win := (*C.GtkWindow)(w.NativeWindow()); win != nil {
			C.fm_window_menu(win)
		}
	})
}

// decorationSettings reads GTK's decoration layout and its title bar
// double click action.
func decorationSettings() (layout, doubleClick string) {
	application.InvokeSync(func() {
		read := func(name string) string {
			cname := C.CString(name)
			defer C.free(unsafe.Pointer(cname))
			value := C.fm_setting(cname)
			if value == nil {
				return ""
			}
			defer C.g_free(C.gpointer(value))
			return C.GoString(value)
		}
		layout = read("gtk-decoration-layout")
		doubleClick = read("gtk-titlebar-double-click")
	})
	return layout, doubleClick
}

// popupMenu shows items as a GTK menu at a point of the window and waits
// for the item chosen, or "" at its close.
func (h *host) popupMenu(ctx context.Context, w application.Window, items []MenuEntry, x, y int) (string, error) {
	if len(items) == 0 {
		return "", nil
	}
	if countRows(items) > maxMenuRows {
		return "", errors.New("the menu has too many rows")
	}
	answer := make(chan string, 2)
	h.menus.mu.Lock()
	if h.menus.open == nil {
		h.menus.open = map[uintptr]chan string{}
	}
	h.menus.next++
	token := h.menus.next
	h.menus.open[token] = answer
	h.menus.mu.Unlock()
	shown := false
	application.InvokeSync(func() {
		win := (*C.GtkWindow)(w.NativeWindow())
		if win == nil {
			return
		}
		m := C.fm_menu_new(C.uintptr_t(token))
		index := 0
		model := buildMenu(m, items, &index)
		C.fm_menu_popup(m, win, model, C.int(x), C.int(y))
		C.g_object_unref(C.gpointer(model))
		shown = true
	})
	if !shown {
		h.menus.mu.Lock()
		delete(h.menus.open, token)
		h.menus.mu.Unlock()
		return "", errors.New("the window is gone")
	}
	select {
	case id := <-answer:
		return id, nil
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

// buildMenu makes the GMenu of items: a run of items between separators is
// a section, which GTK draws a line between.
func buildMenu(m *C.FmMenu, items []MenuEntry, index *int) *C.GMenu {
	menu := C.g_menu_new()
	section := C.g_menu_new()
	flush := func() {
		if C.g_menu_model_get_n_items((*C.GMenuModel)(unsafe.Pointer(section))) > 0 {
			C.g_menu_append_section(menu, nil, (*C.GMenuModel)(unsafe.Pointer(section)))
		}
		C.g_object_unref(C.gpointer(section))
		section = C.g_menu_new()
	}
	for _, item := range items {
		label := C.CString(item.Label)
		switch item.Kind {
		case "separator":
			flush()
		case "submenu":
			sub := buildMenu(m, item.Items, index)
			C.g_menu_append_submenu(section, label, (*C.GMenuModel)(unsafe.Pointer(sub)))
			C.g_object_unref(C.gpointer(sub))
		default:
			id := C.CString(item.ID)
			checked := C.int(-1)
			if item.Checked != nil {
				checked = 0
				if *item.Checked {
					checked = 1
				}
			}
			C.fm_menu_item(m, section, C.int(*index), id, label, checked, gbool(item.Disabled))
			C.free(unsafe.Pointer(id))
			*index++
		}
		C.free(unsafe.Pointer(label))
	}
	flush()
	C.g_object_unref(C.gpointer(section))
	return menu
}

// answerMenu hands a menu's waiting call its answer, once.
func answerMenu(token uintptr, id string) {
	native.mu.Lock()
	h := native.host
	native.mu.Unlock()
	if h == nil {
		return
	}
	h.menus.mu.Lock()
	answer, ok := h.menus.open[token]
	delete(h.menus.open, token)
	h.menus.mu.Unlock()
	if ok {
		answer <- id
	}
}

//export frostmailMenuChosen
func frostmailMenuChosen(token C.uintptr_t, id *C.char) { answerMenu(uintptr(token), C.GoString(id)) }

//export frostmailMenuClosed
func frostmailMenuClosed(token C.uintptr_t) { answerMenu(uintptr(token), "") }

// frostmailDoublePress tells a window's page of a double press at a point
// of it; the page acts when the point is a title bar's own space
// (frontend/src/shell/chrome.ts). It runs on GTK's thread, so the telling
// does not.
//
//export frostmailDoublePress
func frostmailDoublePress(handle C.uintptr_t, x, y C.double) {
	native.mu.Lock()
	h := native.host
	native.mu.Unlock()
	if h == nil {
		return
	}
	w, ok := h.app.Window.GetByID(uint(handle))
	if !ok {
		return
	}
	js := fmt.Sprintf("window.__frostmailDoublePress&&window.__frostmailDoublePress(%d,%d);", int(x), int(y))
	go w.ExecJS(js)
}

// frostmailDecidePolicy answers a web view's navigation: only the app loads
// in a window (allowNavigation), and a link that asks for a new window, as
// every link of the reader's message frame does, opens in the system's
// handler after the opener's check, on the user's own press, and never
// makes a window (ADR-0036). It runs on GTK's thread, so the opening does
// not.
//
//export frostmailDecidePolicy
func frostmailDecidePolicy(_ C.uintptr_t, newWindow C.int, uri *C.char, gesture C.gboolean) C.gboolean {
	native.mu.Lock()
	h := native.host
	native.mu.Unlock()
	n := navigation{URL: C.GoString(uri), NewWindow: newWindow != 0, Gesture: gesture != 0}
	if h == nil {
		return gbool(allowNavigation(n, ""))
	}
	if n.NewWindow {
		h.linkAsked(n.URL, n.Gesture)
	}
	allow := allowNavigation(n, h.getenv("FROSTMAIL_DEV_URL"))
	if !allow && !n.NewWindow {
		h.app.Logger.Debug("a navigation was refused", "target", n.URL)
	}
	return gbool(allow)
}
