package main

import (
	oldcompose "github.com/frostyard/frostmail/internal/desktop/compose"
	"github.com/nsgo-dev/nsgo/base/richeditor"
)

// draftSession is the message text's editor, holding html.
func draftSession(html string) (*richeditor.Session, error) {
	return richeditor.NewSession(richeditor.SessionConfig{Extensions: append(richeditor.StarterKit(richeditor.StarterOptions{}),
		richeditor.TableKit(richeditor.TableOptions{}), deletingKeys()), HTML: html})
}

// deletingKeys gives Backspace and Delete their plain work in the message
// text: each deletes the character before or after the caret. NSGo's rich
// editor (v0.3.0) takes both keys from the platform, and its own keymap
// only deletes a selection, or joins or lifts a block at the block's start
// or end: with the caret inside a line, both keys did nothing.
//
// The extension runs after the editor's own extensions, whose list, code
// block and table keys come first, and before its base keymap, which acts
// only where these commands do not: at a block's start or end, or on a
// selection that is not a caret.
func deletingKeys() richeditor.Extension {
	return richeditor.Extension{Name: "frostmailDeletingKeys", Priority: 1,
		Keys: func(*richeditor.Schema) map[string]richeditor.Command {
			// Backspace after an input rule, such as "--" made a dash,
			// gives the typed text back first, as the base keymap does.
			back := richeditor.ChainCommands(richeditor.UndoInputRule, deleteChar(-1))
			return map[string]richeditor.Command{"Backspace": back, "Shift-Backspace": back, "Delete": deleteChar(1)}
		}}
}

// deleteChar deletes the character before the caret (dir below 0) or after
// it, inside the caret's textblock. It does not apply to a selection that
// is not a caret, at the textblock's start going back or at its end going
// forward, or outside text.
func deleteChar(dir int) richeditor.Command {
	return func(s *richeditor.State, dispatch func(*richeditor.Transaction)) bool {
		sel, ok := s.Selection.(*richeditor.TextSelection)
		if !ok {
			return false
		}
		caret := sel.Cursor()
		if caret == nil || !caret.Parent().InlineContent() {
			return false
		}
		block := caret.Parent()
		// A leaf in the text, an inline image, is 1 position: 1 placeholder.
		const leaf = "\ufffc"
		from, to := caret.Pos, caret.Pos
		if dir < 0 {
			from -= oldcompose.CharBefore(block.TextBetween(0, caret.ParentOffset, "", leaf))
		} else {
			to += oldcompose.CharAfter(block.TextBetween(caret.ParentOffset, block.Content.Size, "", leaf))
		}
		if from == to {
			return false
		}
		if dispatch != nil {
			dispatch(s.Tr().Delete(from, to).ScrollIntoView())
		}
		return true
	}
}
