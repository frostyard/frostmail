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
// text: Backspace deletes the rune before the caret, and Delete the
// character at it. NSGo's rich editor (v0.3.0) takes both keys from the
// platform, and its own keymap only deletes a selection, or joins or lifts
// a block at the block's start or end: with the caret inside a line, both
// keys did nothing.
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
			back := richeditor.ChainCommands(richeditor.UndoInputRule, deleteRuneBefore)
			return map[string]richeditor.Command{"Backspace": back, "Shift-Backspace": back, "Delete": deleteCharAt}
		}}
}

// caretBlock is the textblock that holds the caret, its text with each
// inline leaf as oldcompose.Leaf, and the caret's offset in it; ok is false
// for a selection that is not a caret, or a caret outside text.
func caretBlock(s *richeditor.State) (text string, start, offset int, ok bool) {
	sel, isText := s.Selection.(*richeditor.TextSelection)
	if !isText {
		return "", 0, 0, false
	}
	caret := sel.Cursor()
	if caret == nil || !caret.Parent().InlineContent() {
		return "", 0, 0, false
	}
	block := caret.Parent()
	return block.TextBetween(0, block.Content.Size, "", oldcompose.Leaf), caret.Pos - caret.ParentOffset, caret.ParentOffset, true
}

// deleteRuneBefore deletes the rune before the caret in its textblock, the
// whole of it when the caret is inside it (oldcompose.RuneBefore says why a
// rune). It does not apply at the block's start.
func deleteRuneBefore(s *richeditor.State, dispatch func(*richeditor.Transaction)) bool {
	text, start, offset, ok := caretBlock(s)
	if !ok {
		return false
	}
	from, to := oldcompose.RuneBefore(text, offset)
	if from == to {
		return false
	}
	if dispatch != nil {
		dispatch(s.Tr().Delete(start+from, start+to).ScrollIntoView())
	}
	return true
}

// deleteCharAt deletes the character at the caret in its textblock, the
// whole of it when the caret is inside it. It does not apply at the
// block's end.
func deleteCharAt(s *richeditor.State, dispatch func(*richeditor.Transaction)) bool {
	text, start, offset, ok := caretBlock(s)
	if !ok {
		return false
	}
	from, to := oldcompose.CharAt(text, offset)
	if from == to {
		return false
	}
	if dispatch != nil {
		dispatch(s.Tr().Delete(start+from, start+to).ScrollIntoView())
	}
	return true
}
