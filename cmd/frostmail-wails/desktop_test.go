package main

import "testing"

func TestRGBHex(t *testing.T) {
	for in, want := range map[string]string{
		"rgb(0,120,212)":     "#0078d4",
		" rgb(255, 0, 16) ":  "#ff0010",
		"rgb(0,122,255)":     "#007aff",
		"":                   "",
		"#0078d4":            "",
		"rgb(0,120)":         "",
		"rgb(0,120,212,255)": "",
		"rgb(0,120,256)":     "",
		"rgb(-1,120,212)":    "",
		"rgb(a,120,212)":     "",
		"rgb(0,120,212":      "",
	} {
		if got := rgbHex(in); got != want {
			t.Errorf("rgbHex(%q) = %q, want %q", in, got, want)
		}
	}
}

// A window's first size is no larger than the work area: the main window
// asks for 1200 by 780, and a screen of 1280 by 800 pixels with a taskbar
// 48 high leaves 752.
func TestFitWorkArea(t *testing.T) {
	for _, c := range []struct {
		width, height, areaWidth, areaHeight, dpi int
		wantWidth, wantHeight                     int
	}{
		{1200, 780, 1280, 752, 96, 1200, 752},
		{1200, 780, 1920, 1032, 96, 1200, 780},
		{1200, 780, 1024, 720, 96, 1024, 720},
		// At 150% a screen of 1920 by 1080 pixels is 1280 by 720 units.
		{1200, 780, 1920, 1008, 144, 1200, 672},
		{720, 560, 1280, 752, 96, 720, 560},
		// An area that was not read changes nothing.
		{1200, 780, 0, 0, 96, 1200, 780},
		{1200, 780, 1280, 752, 0, 1200, 780},
	} {
		w, h := fitWorkArea(c.width, c.height, c.areaWidth, c.areaHeight, c.dpi)
		if w != c.wantWidth || h != c.wantHeight {
			t.Errorf("fitWorkArea(%d, %d, %d, %d, %d) = %d, %d, want %d, %d", c.width, c.height, c.areaWidth, c.areaHeight, c.dpi, w, h, c.wantWidth, c.wantHeight)
		}
	}
}
