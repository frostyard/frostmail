//go:build integration && linux

package main

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"testing"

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
