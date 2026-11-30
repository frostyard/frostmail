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

// editorTest is the message text's editor alone, in a test app. Its
// session belongs to the app's goroutine, which a real window's suite runs
// apart from the test's: every call goes there by Post.
type editorTest struct {
	*nsgotest.App
	s *richeditor.Session
}

// messageText starts the message text's editor alone, holding html, on a
// desktop of os, with the keyboard in it and the caret at its end.
func messageText(t *testing.T, os core.OS, html string) editorTest {
	t.Helper()
	s, err := draftSession(html)
	if err != nil {
		t.Fatal(err)
	}
	a := nsgotest.Start(t, func(*core.Scope) core.Node {
		return rich.View{Editor: s, Label: "Message text", AutoFocus: true, Style: core.Style{Width: core.Pt(500), Height: core.Pt(300)}}
	}, nsgotest.Environment(core.Environment{OS: os, Idiom: core.IdiomDesktop}))
	e := editorTest{a, s}
	a.Press("id:rich-editor-content")
	e.run(func() { s.Dispatch(s.State().Tr().SetSelection(richeditor.SelectionAtEnd(s.State().Doc))) })
	return e
}

// run runs f on the app's goroutine, and waits for it.
func (e editorTest) run(f func()) {
	e.Post(f)
	e.Settle()
}

// at selects from a to b in the document's positions: a caret where they
// are the same.
func (e editorTest) at(a, b int) {
	e.run(func() { e.s.Dispatch(e.s.State().Tr().SetSelection(richeditor.TextSelectionAt(e.s.State().Doc, a, b))) })
}

// text is the document's text, blocks apart by a blank line.
func (e editorTest) text() string {
	var out string
	e.run(func() { out = e.s.Text() })
	return out
}

func (e editorTest) html() string {
	var out string
	e.run(func() { out = e.s.HTML() })
	return out
}

func (e editorTest) head() int {
	var out int
	e.run(func() { out = e.s.State().Selection.Head() })
	return out
}

// TestBackspaceAndDeleteEditTheMessageText checks the deleting keys in the
// message text: with the caret inside a line, Backspace deletes the rune
// before it and Delete the character after it, on Linux and on macOS.
// Seen on Linux before this: both keys did nothing there.
func TestBackspaceAndDeleteEditTheMessageText(t *testing.T) {
	for _, os := range []core.OS{core.OSLinux, core.OSMacOS} {
		t.Run(string(os), func(t *testing.T) {
			e := messageText(t, os, "")
			e.Type("role:textbox", "hello")
			e.Key("backspace")
			if got := e.text(); got != "hell" {
				t.Fatalf("Backspace at the end of %q left %q", "hello", got)
			}
			e.Key("left")
			e.Key("left")
			e.Key("delete")
			if got := e.text(); got != "hel" {
				t.Fatalf("Delete inside %q left %q", "hell", got)
			}
			e.Key("shift+backspace")
			if got := e.text(); got != "hl" {
				t.Fatalf("Shift+Backspace inside %q left %q", "hel", got)
			}
			if got := e.head(); got != 2 {
				t.Errorf("the caret is at %d after the deletions, want 2", got)
			}
			// Delete takes the last character; then, at the end of the
			// text, it has nothing to take.
			e.Key("delete")
			if got := e.text(); got != "h" {
				t.Fatalf("Delete before the last character of %q left %q", "hl", got)
			}
			e.Key("delete")
			if got := e.text(); got != "h" {
				t.Fatalf("Delete at the end of the text left %q", got)
			}
		})
	}
}

// TestDeletingKeysTakeRunesAndCharacters checks how much each key takes:
// Backspace 1 rune, Delete the whole character at the caret, also from
// inside it, and neither a line break with the character beside it.
func TestDeletingKeysTakeRunesAndCharacters(t *testing.T) {
	t.Run("Backspace takes a rune", func(t *testing.T) {
		e := messageText(t, core.OSLinux, "<p>ok xe\u0301</p>")
		e.Key("backspace")
		if got := e.text(); got != "ok xe" {
			t.Fatalf("Backspace after an accent left %q, want the accent gone", got)
		}
	})
	t.Run("Delete takes a joined emoji", func(t *testing.T) {
		e := messageText(t, core.OSLinux, "<p>a👩\u200d💻b</p>")
		e.at(2, 2) // after "a"
		e.Key("delete")
		if got := e.text(); got != "ab" {
			t.Fatalf("Delete before a joined emoji left %q", got)
		}
	})
	t.Run("Delete after a broken joined emoji takes only the letter", func(t *testing.T) {
		e := messageText(t, core.OSLinux, "<p>👩\u200d💻x</p>")
		e.at(6, 6) // before "x"
		e.Key("backspace")
		if got := e.text(); got != "👩\u200dx" {
			t.Fatalf("Backspace after a joined emoji left %q, want its last rune gone", got)
		}
		e.Key("delete")
		if got := e.text(); got != "👩\u200d" {
			t.Fatalf("Delete before the letter after an emoji and a joiner left %q, want only the letter gone", got)
		}
	})
	t.Run("Delete inside a flag takes the flag", func(t *testing.T) {
		e := messageText(t, core.OSLinux, "<p>a🇩🇪b</p>")
		e.at(4, 4) // between the flag's 2 regional indicators
		e.Key("delete")
		if got := e.text(); got != "ab" {
			t.Fatalf("Delete inside a flag left %q, want no half of it", got)
		}
	})
	t.Run("Delete keeps a line break after a joiner", func(t *testing.T) {
		e := messageText(t, core.OSLinux, "<p>a\u200d<br>b</p>")
		e.at(1, 1) // before "a"
		e.Key("delete")
		if got := e.html(); got != "<p><br>b</p>" {
			t.Fatalf("Delete before %q left %s, want the line break kept", "a\u200d", got)
		}
	})
}

// TestBackspaceUndoesWhatAnInputMethodTakesBack checks the editor's other
// use of Backspace: NSGo's rich editor sends it once for each rune that the
// field it types through loses, as when an input method takes back what it
// typed. Exactly those runes go, not the text before them.
func TestBackspaceUndoesWhatAnInputMethodTakesBack(t *testing.T) {
	if nsgotest.Target() != "" {
		// On a platform, Clear presses Ctrl+A and Backspace, which the
		// editor's keys take: the whole text is selected and deleted, and
		// the field it types through loses nothing by itself.
		t.Skip("only the headless field loses text by itself, as an input method makes it")
	}
	e := messageText(t, core.OSLinux, "<p>ab</p>")
	e.Type("role:textbox", "xe\u0301")
	if got := e.text(); got != "abxe\u0301" {
		t.Fatalf("typing gave %q", got)
	}
	e.Clear("role:textbox")
	if got := e.text(); got != "ab" {
		t.Fatalf("the field lost %q, and the text is %q, want %q", "xe\u0301", got, "ab")
	}
}

// TestDeletingKeysKeepTheEditorsOwnWork checks that the editor's own
// handling of the deleting keys still comes first where it applies: a
// selection, a block's start, a list item's start, an input rule just run,
// and Ctrl+Backspace's word.
func TestDeletingKeysKeepTheEditorsOwnWork(t *testing.T) {
	t.Run("a selection", func(t *testing.T) {
		e := messageText(t, core.OSLinux, "<p>one two</p>")
		e.at(5, 8) // "two"
		e.Key("backspace")
		if got := e.text(); got != "one " {
			t.Fatalf("Backspace over a selection of 3 left %q", got)
		}
	})
	t.Run("a block's start", func(t *testing.T) {
		e := messageText(t, core.OSLinux, "<p>one</p><p>two</p>")
		e.at(6, 6) // the second paragraph's start
		e.Key("backspace")
		if got := e.text(); got != "onetwo" {
			t.Fatalf("Backspace at a paragraph's start left %q", got)
		}
	})
	t.Run("a list item's start", func(t *testing.T) {
		e := messageText(t, core.OSLinux, "<ul><li><p>item</p></li></ul><p>after</p>")
		e.at(3, 3) // the list item's start
		e.Key("backspace")
		if html := e.html(); html != "<p>item</p><p>after</p>" {
			t.Fatalf("Backspace at a list item's start left %s, want the item lifted out of the list", html)
		}
	})
	t.Run("an input rule", func(t *testing.T) {
		e := messageText(t, core.OSLinux, "")
		e.Type("role:textbox", "a--")
		if got := e.text(); got != "a—" {
			t.Fatalf("typing %q gave %q, want the rule's dash", "a--", got)
		}
		e.Key("backspace")
		if got := e.text(); got != "a--" {
			t.Fatalf("Backspace after the rule left %q, want the typed text back", got)
		}
	})
	t.Run("a word", func(t *testing.T) {
		e := messageText(t, core.OSLinux, "<p>one two</p>")
		e.Key("ctrl+backspace")
		if got := e.text(); got != "one " {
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
