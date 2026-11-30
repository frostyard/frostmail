//go:build linux && integration

package main

import (
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/base/richeditor"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
	rich "github.com/nsgo-dev/nsgo/ui/richeditor"
)

// messageText starts the message text's editor alone, holding html, on a
// desktop of os, with the keyboard in it and the caret at its end.
func messageText(t *testing.T, os core.OS, html string) (*nsgotest.App, *richeditor.Session) {
	t.Helper()
	s, err := draftSession(html)
	if err != nil {
		t.Fatal(err)
	}
	a := nsgotest.Start(t, func(*core.Scope) core.Node {
		return rich.View{Editor: s, Label: "Message text", AutoFocus: true, Style: core.Style{Width: core.Pt(500), Height: core.Pt(300)}}
	}, nsgotest.Environment(core.Environment{OS: os, Idiom: core.IdiomDesktop}))
	a.Press("id:rich-editor-content")
	s.Dispatch(s.State().Tr().SetSelection(richeditor.SelectionAtEnd(s.State().Doc)))
	return a, s
}

// at selects from a to b in the document's positions: a caret where they
// are the same.
func at(s *richeditor.Session, a, b int) {
	s.Dispatch(s.State().Tr().SetSelection(richeditor.TextSelectionAt(s.State().Doc, a, b)))
}

// TestBackspaceAndDeleteEditTheMessageText checks the deleting keys in the
// message text: with the caret inside a line, Backspace deletes the
// character before it and Delete the one after it, on Linux and on macOS.
// Seen on Linux before this: both keys did nothing there.
func TestBackspaceAndDeleteEditTheMessageText(t *testing.T) {
	for _, os := range []core.OS{core.OSLinux, core.OSMacOS} {
		t.Run(string(os), func(t *testing.T) {
			a, s := messageText(t, os, "")
			a.Type("role:textbox", "hello")
			a.Key("backspace")
			if got := s.Text(); got != "hell" {
				t.Fatalf("Backspace at the end of %q left %q", "hello", got)
			}
			a.Key("left")
			a.Key("left")
			a.Key("delete")
			if got := s.Text(); got != "hel" {
				t.Fatalf("Delete inside %q left %q", "hell", got)
			}
			a.Key("shift+backspace")
			if got := s.Text(); got != "hl" {
				t.Fatalf("Shift+Backspace inside %q left %q", "hel", got)
			}
			if got := s.State().Selection.Head(); got != 2 {
				t.Errorf("the caret is at %d after the deletions, want 2", got)
			}
			// Delete takes the last character; then, at the end of the
			// text, it has nothing to take.
			a.Key("delete")
			if got := s.Text(); got != "h" {
				t.Fatalf("Delete before the last character of %q left %q", "hl", got)
			}
			a.Key("delete")
			if got := s.Text(); got != "h" {
				t.Fatalf("Delete at the end of the text left %q", got)
			}
		})
	}
}

// TestDeletingKeysKeepTheEditorsOwnWork checks that the editor's own
// handling of the deleting keys still comes first where it applies: a
// selection, a block's start, a list item's start, an input rule just run,
// and Ctrl+Backspace's word.
func TestDeletingKeysKeepTheEditorsOwnWork(t *testing.T) {
	t.Run("a whole character", func(t *testing.T) {
		a, s := messageText(t, core.OSLinux, "<p>ok 👩\u200d💻</p>")
		a.Key("backspace")
		if got := s.Text(); got != "ok " {
			t.Fatalf("Backspace after a joined emoji left %q", got)
		}
	})
	t.Run("a selection", func(t *testing.T) {
		a, s := messageText(t, core.OSLinux, "<p>one two</p>")
		at(s, 5, 8) // "two"
		a.Key("backspace")
		if got := s.Text(); got != "one " {
			t.Fatalf("Backspace over a selection of 3 left %q", got)
		}
	})
	t.Run("a block's start", func(t *testing.T) {
		a, s := messageText(t, core.OSLinux, "<p>one</p><p>two</p>")
		at(s, 6, 6) // the second paragraph's start
		a.Key("backspace")
		if got := s.Text(); got != "onetwo" {
			t.Fatalf("Backspace at a paragraph's start left %q", got)
		}
	})
	t.Run("a list item's start", func(t *testing.T) {
		a, s := messageText(t, core.OSLinux, "<ul><li><p>item</p></li></ul><p>after</p>")
		at(s, 3, 3) // the list item's start
		a.Key("backspace")
		if html := s.HTML(); html != "<p>item</p><p>after</p>" {
			t.Fatalf("Backspace at a list item's start left %s, want the item lifted out of the list", html)
		}
	})
	t.Run("an input rule", func(t *testing.T) {
		a, s := messageText(t, core.OSLinux, "")
		a.Type("role:textbox", "a--")
		if got := s.Text(); got != "a—" {
			t.Fatalf("typing %q gave %q, want the rule's dash", "a--", got)
		}
		a.Key("backspace")
		if got := s.Text(); got != "a--" {
			t.Fatalf("Backspace after the rule left %q, want the typed text back", got)
		}
	})
	t.Run("a word", func(t *testing.T) {
		a, s := messageText(t, core.OSLinux, "<p>one two</p>")
		a.Key("ctrl+backspace")
		if got := s.Text(); got != "one " {
			t.Fatalf("Ctrl+Backspace left %q, want the last word gone", got)
		}
	})
}

// TestComposeBackspaceDeletesInTheMessageText checks the keys in the
// compose window itself, where the draft's editor is made.
func TestComposeBackspaceDeletesInTheMessageText(t *testing.T) {
	a := fixtureWorkspace(t)
	a.Press("label:Compose")
	a.WaitFor("id:rich-editor-content", 5*time.Second)
	a.Press("id:rich-editor-content")
	a.Type("label:Message text", "Helloo")
	a.WaitFor("id:rich-editor-content >> text:Helloo", 5*time.Second)
	a.Key("backspace")
	a.Key("left")
	a.Key("left")
	a.Key("delete")
	a.WaitFor("id:rich-editor-content >> text:Helo", 5*time.Second)
}
