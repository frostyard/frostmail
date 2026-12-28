//go:build integration && linux

package main

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/config"
)

// TestComposePlatformDrop starts at Wails' native-to-page handoff. It
// exercises target lookup, the return to Go and the drop's draft RPC.
// It does not drive GTK's drag source or a real document portal.
func TestComposePlatformDrop(t *testing.T) {
	t.Setenv("FLATPAK_ID", "")
	requests := make(chan api.DraftAttachParams, 2)
	serveLiveCompose(t, &closeDraftRPC{attach: requests})
	first := openLiveDropReply(t, 481)
	second := openLiveDropReply(t, 482)
	first.(*application.WebviewWindow).InitiateFrontendDropProcessing([]string{"/tmp/notes.txt"}, 100, 150)
	waitFor(t, "the dropped file to become an attachment", func() bool {
		return askIn(t, first, `return !!document.querySelector('[aria-label="Remove notes.txt"]')`) == "true"
	})
	select {
	case p := <-requests:
		if p.ID != 481 || p.Path != "/tmp/notes.txt" {
			t.Errorf("draft.attach got %+v, want draft 481 and the dropped path", p)
		}
	default:
		t.Error("no attachment request reached the socket")
	}
	if got := askIn(t, second, `return !!document.querySelector('[data-attachment]')`); got != "false" {
		t.Errorf("the other compose window showed an attachment: %s", got)
	}
}

// TestComposeFlatpakEnablesPlatformDrop checks the flag injected by Wails
// when the shell's environment selects the Flatpak path.
func TestComposeFlatpakEnablesPlatformDrop(t *testing.T) {
	t.Setenv("FLATPAK_ID", config.AppID)
	serveLiveCompose(t, &closeDraftRPC{})
	w := openLiveDropReply(t, 483)
	if got := askIn(t, w, `return window._wails.flags.enableFileDrop`); got != "true" {
		t.Errorf("Wails enableFileDrop in Flatpak compose = %s, want true", got)
	}
}

// TestComposeDrags drags with the X server's pointer from another window to
// the message body: a web link and text reach the page, and files attach,
// though a link and a file both offer text/uri-list. It drags them in turn
// into one window, so each drag must be judged on its own.
func TestComposeDrags(t *testing.T) {
	const link = "https://example.test/page"
	links := []offer{
		{"text/uri-list", link + "\r\n"},
		{"text/html", `<a href="` + link + `">Example page</a>`},
		{"text/plain", link},
	}
	files := []offer{{"text/uri-list", "file:///tmp/notes.txt\r\n"}, {"text/plain", "/tmp/notes.txt"}}
	for _, install := range []struct{ name, flatpak string }{{"host", ""}, {"Flatpak", config.AppID}} {
		t.Run(install.name, func(t *testing.T) {
			t.Setenv("FLATPAK_ID", install.flatpak)
			requests := make(chan api.DraftAttachParams, 2)
			serveLiveCompose(t, &closeDraftRPC{attach: requests})
			w := openLiveDropReply(t, 484)
			askIn(t, w, `window.liveDrops = 0; window.addEventListener('drop', () => window.liveDrops++, true)`)
			drops := func() string { return askIn(t, w, `return window.liveDrops`) }
			linked := func() string {
				return askIn(t, w, `return document.querySelectorAll('[aria-label="Message body"] a[href="`+link+`"]').length`)
			}

			dragToBody(t, w, links, false)
			waitFor(t, "the dragged link in the message body", func() bool { return linked() == "1" })
			dragToBody(t, w, []offer{{"text/plain", "dragged words"}}, false)
			waitFor(t, "the dragged text in the message body", func() bool {
				return askIn(t, w, `return document.querySelector('[aria-label="Message body"]').textContent.includes('dragged words')`) == "true"
			})
			if got := drops(); got != "2" {
				t.Errorf("the page got %s drops; want the link's and the text's", got)
			}

			dragToBody(t, w, files, true)
			if install.flatpak == "" {
				waitFor(t, "the dragged file to become an attachment", func() bool {
					return askIn(t, w, `return !!document.querySelector('[aria-label="Remove notes.txt"]')`) == "true"
				})
				if p := <-requests; p.Path != "/tmp/notes.txt" {
					t.Errorf("draft.attach got path %q; want the dragged file's", p.Path)
				}
			} else {
				// No portal granted this path, so the shell refuses it: the
				// error shows that the file came by GTK, not by the page.
				waitFor(t, "the refused path's error", func() bool {
					return strings.Contains(askIn(t, w, `return document.querySelector('[role="alert"]')?.textContent ?? ''`),
						"notes.txt was not attached")
				})
			}
			if got := drops(); got != "2" {
				t.Errorf("the page got %s drops after the file's; want it left to GTK", got)
			}

			dragToBody(t, w, links, false)
			waitFor(t, "a link dragged after a file in the message body", func() bool { return linked() == "2" })
		})
	}
}

// dragToBody drags offers from a window of their own onto w's message body.
// It releases once the page has seen the drag, which WebKit tells it only
// after reading the data, and, for a native drop, once GTK takes it.
func dragToBody(t *testing.T, w application.Window, offers []offer, native bool) {
	t.Helper()
	const title = "Frostmail drag source"
	closeSource := openDragSource(title, offers)
	defer closeSource()
	source := xdotool(t, "search", "--sync", "--onlyvisible", "--name", "^"+title+"$")
	live.host.setTitle(w, w.Name())
	raise(w)
	target := xdotool(t, "search", "--sync", "--onlyvisible", "--name", "^"+w.Name()+"$")
	apart(t, source, target)
	xdotool(t, "windowactivate", "--sync", source)
	askIn(t, w, `window.liveOver = false;
		document.querySelector('[aria-label="Message body"]').addEventListener('dragover', () => { window.liveOver = true; }, { once: true })`)
	xdotool(t, "mousemove", "--window", source, "100", "100", "mousedown", "1")
	released := false
	defer func() {
		if !released {
			xdotool(t, "mouseup", "1")
		}
	}()
	for x := 110; x <= 150; x += 10 {
		xdotool(t, "mousemove", "--window", source, strconv.Itoa(x), "100")
	}
	step := 0
	waitFor(t, "the drag over the message body", func() bool {
		step++
		xdotool(t, "mousemove", "--window", target, strconv.Itoa(400+step%5), "400")
		return askIn(t, w, `return window.liveOver`) == "true" && (!native || takesDrops(w))
	})
	xdotool(t, "mouseup", "1")
	released = true
}

// apart puts the drag's two windows beside each other, so that neither
// covers the other whichever the window manager has in front.
func apart(t *testing.T, source, target string) {
	t.Helper()
	xdotool(t, "windowmove", target, "0", "0", "windowmove", source, "1000", "40")
	waitFor(t, "the drag's windows to be side by side", func() bool {
		at := func(id string) (x int) {
			_, _ = fmt.Sscanf(xdotool(t, "getwindowgeometry", "--shell", id), "WINDOW="+id+"\nX=%d", &x)
			return x
		}
		return at(source) >= 1000 && at(target) < 100
	})
}

// xdotool runs an xdotool command and returns what it prints, trimmed.
func xdotool(t *testing.T, args ...string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second) // --sync waits forever
	defer cancel()
	out, err := exec.CommandContext(ctx, "xdotool", args...).CombinedOutput()
	if err != nil {
		t.Fatalf("xdotool %v: %v: %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func openLiveDropReply(t *testing.T, id int64) application.Window {
	t.Helper()
	w := openLiveReply(t, id)
	t.Cleanup(func() {
		// Finish the native close before the fixture's socket is removed.
		// Later tests must not inherit a compose window covering the reader.
		live.app.Event.EmitEvent(&application.CustomEvent{Name: eventComposeCloseState, Sender: w.Name(), Data: "finish"})
		waitFor(t, "the drop test's compose window to be removed", func() bool {
			_, open := live.app.Window.GetByName(w.Name())
			return !open
		})
	})
	return w
}

func (r *closeDraftRPC) attachDropped(ctx context.Context, params jsontext.Value) (any, error) {
	var p api.DraftAttachParams
	if err := json.Unmarshal(params, &p); err != nil {
		return nil, err
	}
	if r.attach != nil {
		select {
		case r.attach <- p:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	return api.DraftAttachment{ID: 1, Filename: "notes.txt", Size: 5, ContentType: "text/plain"}, nil
}
