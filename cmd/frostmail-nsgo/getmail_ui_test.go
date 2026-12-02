//go:build linux && integration

package main

import (
	"testing"
	"time"
)

// TestGetMailInToolbarAndNarrowMenu: Get Mail is an accessible button in the
// Mail toolbar, and the same action is in the narrow window's menu.
func TestGetMailInToolbarAndNarrowMenu(t *testing.T) {
	a := fixtureWorkspace(t)
	a.WaitFor("label:Get Mail", 10*time.Second)
	a.Press("label:Get Mail")

	narrow := fixtureSized(t, "", 600, 700)
	narrow.Press("label:More")
	narrow.WaitFor("text:Get Mail", 8*time.Second)
}
