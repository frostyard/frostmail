//go:build js && wasm

package main

import "syscall/js"

// pageHidden reports whether a person cannot see Mail. In Lodge the bridge
// checks if the tab is hidden or another Lodge app is in front. Outside Lodge,
// the document's visibilityState gives the answer.
func pageHidden() bool {
	host := js.Global().Get("frostmailLodge")
	if host.IsUndefined() {
		return js.Global().Get("document").Get("visibilityState").String() != "visible"
	}
	return host.Call("hidden").Bool()
}

// showInLodge asks the bridge to bring Mail forward at route with lodge.open.
// It reports true in Lodge. Outside Lodge, it does nothing and reports false.
func showInLodge(route string) bool {
	host := js.Global().Get("frostmailLodge")
	if host.IsUndefined() {
		return false
	}
	host.Call("show", route)
	return true
}
