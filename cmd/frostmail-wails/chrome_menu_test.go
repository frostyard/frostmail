package main

import (
	"slices"
	"testing"
)

// A text field's menu in a web view keeps editing and spelling, and a
// separator only between 2 kept items.
func TestMenuKeeps(t *testing.T) {
	sep := menuItem{separator: true}
	item := func(name string) menuItem { return menuItem{name: name} }
	for _, c := range []struct {
		what string
		in   []menuItem
		want []string
	}{
		{
			"the menu WebView2 showed in the search field",
			[]menuItem{item("spellcheck"), sep, item("importPasswords"), sep, item("cut"), item("copy"), item("paste"), item("pasteAndMatchStyle"), sep, item("moreTools"), sep, item("inspectElement")},
			[]string{"spellcheck", "-", "cut", "copy", "paste", "pasteAndMatchStyle"},
		},
		{"a name nobody knows is left out", []menuItem{item("copy"), item("somethingNew"), item("other")}, []string{"copy"}},
		{"no separator first or last", []menuItem{sep, item("cut"), sep}, []string{"cut"}},
		{"no 2 separators together", []menuItem{item("undo"), sep, item("share"), sep, item("selectAll")}, []string{"undo", "-", "selectAll"}},
		{"nothing kept is nothing", []menuItem{item("back"), sep, item("reload"), sep, item("print")}, []string{}},
		{"an item that could not be read is left out", []menuItem{{}, item("redo")}, []string{"redo"}},
		{"no menu", nil, []string{}},
	} {
		keep := menuKeeps(c.in)
		if len(keep) != len(c.in) {
			t.Fatalf("%s: %d answers for %d items", c.what, len(keep), len(c.in))
		}
		got := []string{}
		for i, name := range menuNames(c.in) {
			if keep[i] {
				got = append(got, name)
			}
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: kept %v, want %v", c.what, got, c.want)
		}
	}
}
