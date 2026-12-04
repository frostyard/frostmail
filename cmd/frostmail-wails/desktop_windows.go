//go:build windows

package main

import (
	"fmt"
	"path/filepath"
	"sync"
	"syscall"
	"unsafe"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/w32"
)

// What Windows' desktop gives the app beside the page's policy
// (native_windows.go): the app's options there, the accent, the count on
// the taskbar and the screen a window opens on
// (docs/plans/0022-the-wails-client-on-windows.md, Phase 3). Nothing here
// is exported: the suite kit takes this file as it takes that one.

// testAppName is the name a test's instance (FROSTMAIL_INSTANCE) gives
// Wails. Wails' notification service writes the name to the user's
// registry at every start (Software\Classes\AppUserModelId\<name>, with an
// activator that names the running program), so a test's run under the
// app's own name would point the installed app's notifications at the
// test program.
const testAppName = "Frostmail-test"

// desktopOptions sets the app's options for Windows.
func (h *host) desktopOptions(o *application.Options) {
	// Compose and reminder windows outlive the main window, and the tray
	// keeps the app when the user chose it (ADR-0060): the app decides
	// when the last window's closing ends it (host.closed), as on Linux.
	o.Windows.DisableQuitOnLastWindowClosed = true
	// WebView2's data is the machine's own, so it goes under the local
	// folder, beside maild's data, and not in the roaming one under the
	// program file's name, which is Wails' default. A test's instance has
	// a folder of its own.
	if local := h.getenv("LOCALAPPDATA"); local != "" {
		o.Windows.WebviewUserDataPath = filepath.Join(local, "Frostmail"+instanceSuffix(h.getenv), "WebView2")
	}
	if h.getenv("FROSTMAIL_INSTANCE") != "" {
		o.Name = testAppName
	}
}

// accent is Windows' accent color as "#rrggbb", or "" when it cannot be
// read: the page then keeps its own.
func (h *host) accent() string {
	rgb, err := w32.GetAccentColor()
	if err != nil {
		return ""
	}
	return rgbHex(rgb)
}

var (
	user32               = syscall.NewLazyDLL("user32.dll")
	systemParametersInfo = user32.NewProc("SystemParametersInfoW")
	getDpiForSystem      = user32.NewProc("GetDpiForSystem")
	enableMenuItem       = user32.NewProc("EnableMenuItem")
	setMenuDefaultItem   = user32.NewProc("SetMenuDefaultItem")
)

// mainLeastWidth is the least width of the main window. Windows' 3 caption
// buttons are 46 wide where the desktop's are 28 with gaps of 4, so the
// toolbar's last group is 46 wider and the row's padding 8 less (the page's
// Toolbar.tsx): at 840 the search field keeps the width it has at the
// least width elsewhere, where at 800 it would have none.
const mainLeastWidth = mainMinWidth + 40

// spiGetWorkArea asks SystemParametersInfo for the main screen's work
// area.
const spiGetWorkArea = 0x0030

// fitScreen is a window's first size, no larger than the work area of the
// main screen: the screen without the taskbar. Wails centers a window, so
// one taller than the work area would start with its title bar above the
// screen. The sizes are in the units Wails takes, which it scales by the
// screen's DPI; the work area is in pixels.
func (h *host) fitScreen(width, height int) (int, int) {
	var area struct{ left, top, right, bottom int32 }
	ok, _, _ := systemParametersInfo.Call(spiGetWorkArea, 0, uintptr(unsafe.Pointer(&area)), 0)
	if ok == 0 {
		return width, height
	}
	dpi := 96
	if getDpiForSystem.Find() == nil {
		if d, _, _ := getDpiForSystem.Call(); d != 0 {
			dpi = int(d)
		}
	}
	return fitWorkArea(width, height, int(area.right-area.left), int(area.bottom-area.top), dpi)
}

// taskbar is the taskbar's list, which takes the count's icon. It is made
// once, on the app's thread.
var taskbar struct {
	once sync.Once
	list *w32.ITaskbarList3
}

// taskbarCount lays the All Inboxes count over the app's taskbar button:
// the main window's, which is the button a click on the taskbar brings
// forward. Wails' own badge (its dock service) goes to the window that has
// the focus and to none when the app is behind another, which is when
// mail arrives. No count takes the icon off.
func (h *host) taskbarCount(n int64) {
	w, ok := h.window(mainWindow)
	if !ok || h.stopped.Load() {
		return
	}
	label := badgeLabel(n)
	application.InvokeAsync(func() {
		hwnd := w32.HWND(uintptr(w.NativeWindow()))
		if hwnd == 0 {
			return
		}
		taskbar.once.Do(func() {
			list, err := w32.NewTaskbarList3()
			if err != nil {
				h.app.Logger.Warn("the taskbar takes no count", "err", err)
				return
			}
			taskbar.list = list
		})
		if taskbar.list == nil {
			return
		}
		if label == "" {
			if err := taskbar.list.SetOverlayIcon(hwnd, 0, nil); err != nil {
				h.app.Logger.Warn("the taskbar's count was not taken off", "err", err)
			}
			return
		}
		file, err := badgePNG(label, w32.GetSystemMetrics(w32.SM_CXSMICON))
		if err != nil {
			h.app.Logger.Warn("the taskbar's count was not drawn", "err", err)
			return
		}
		icon, err := w32.CreateSmallHIconFromImage(file)
		if err != nil || icon == 0 {
			h.app.Logger.Warn("the taskbar's count made no icon", "err", err)
			return
		}
		defer w32.DestroyIcon(icon)
		description, _ := syscall.UTF16PtrFromString(fmt.Sprintf("%d unread", n))
		if err := taskbar.list.SetOverlayIcon(hwnd, icon, description); err != nil {
			h.app.Logger.Warn("the taskbar did not take the count", "err", err)
			return
		}
		h.app.Logger.Debug("the taskbar has the count", "label", label)
	})
}

// windowMenu shows Windows' system menu of a window at the pointer, as a
// right click on a title bar that Windows draws does: Restore, Move,
// Size, Minimize, Maximize, Close. The page draws the title bar, so the
// press reaches the page and the page asks for the menu
// (Shell.ShowWindowMenu). Windows keeps the menu's items in step with the
// window only when it opens the menu itself, so the ones a maximized
// window has no use for are grayed here. The command chosen goes to the
// window as Windows' own would.
func (h *host) windowMenu(w application.Window) {
	native.mu.Lock()
	skip := native.skip.systemMenu
	native.mu.Unlock()
	if skip {
		return
	}
	application.InvokeAsync(func() {
		hwnd := w32.HWND(uintptr(w.NativeWindow()))
		if hwnd == 0 {
			return
		}
		menu := w32.GetSystemMenu(hwnd, false)
		if menu == 0 {
			return
		}
		x, y, ok := w32.GetCursorPos()
		if !ok {
			return
		}
		for command, on := range systemMenuState(w32.IsZoomed(hwnd)) {
			state := uintptr(w32.MF_BYCOMMAND | w32.MF_ENABLED)
			if !on {
				state = w32.MF_BYCOMMAND | w32.MF_GRAYED
			}
			_, _, _ = enableMenuItem.Call(uintptr(menu), uintptr(command), state)
		}
		_, _, _ = setMenuDefaultItem.Call(uintptr(menu), w32.SC_CLOSE, 0)
		w32.SetForegroundWindow(hwnd)
		command := w32.TrackPopupMenuCommand(menu, w32.TPM_LEFTALIGN|w32.TPM_TOPALIGN|w32.TPM_RIGHTBUTTON, int32(x), int32(y), hwnd, nil)
		if command != 0 {
			w32.PostMessage(hwnd, w32.WM_SYSCOMMAND, command, 0)
		}
	})
}

// systemMenuState says which commands of the system menu a window can
// take: a maximized one is restored and neither moved, sized nor
// maximized, and one that is not has nothing to restore.
func systemMenuState(maximized bool) map[uint32]bool {
	return map[uint32]bool{
		w32.SC_RESTORE:  maximized,
		w32.SC_MOVE:     !maximized,
		w32.SC_SIZE:     !maximized,
		w32.SC_MAXIMIZE: !maximized,
		w32.SC_MINIMIZE: true,
		w32.SC_CLOSE:    true,
	}
}
