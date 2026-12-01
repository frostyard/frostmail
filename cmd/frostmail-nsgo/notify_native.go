//go:build !js

package main

// The desktop app keeps its window's notice and orders its own window front.
func pageHidden() bool        { return false }
func showInLodge(string) bool { return false }
