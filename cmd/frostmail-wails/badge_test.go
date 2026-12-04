package main

import (
	"bytes"
	"image/png"
	"testing"
)

func TestBadgeLabel(t *testing.T) {
	for n, want := range map[int64]string{-3: "", 0: "", 1: "1", 9: "9", 10: "10", 99: "99", 100: "99+", 690000: "99+"} {
		if got := badgeLabel(n); got != want {
			t.Errorf("badgeLabel(%d) = %q, want %q", n, got, want)
		}
	}
}

// The badge is a disc of the badge's color with the label in white on it:
// its corners are clear, its edge is filled, and a label leaves white
// pixels that a badge with no label does not have. Each label's ink stays
// inside the disc's square, with a margin.
func TestBadgeImage(t *testing.T) {
	for _, size := range []int{16, 20, 24, 32} {
		empty := badgeImage("", size)
		if _, _, _, a := empty.At(0, 0).RGBA(); a != 0 {
			t.Errorf("size %d: the corner is not clear", size)
		}
		if got := empty.RGBAAt(size/2, 1); got != badgeColor {
			t.Errorf("size %d: the disc's top is %v, want the badge's color", size, got)
		}
		for _, label := range []string{"1", "42", "99+"} {
			img := badgeImage(label, size)
			white, left, right, top, bottom := 0, size, -1, size, -1
			for y := range size {
				for x := range size {
					if img.RGBAAt(x, y) != empty.RGBAAt(x, y) {
						white++
						left, right = min(left, x), max(right, x)
						top, bottom = min(top, y), max(bottom, y)
					}
				}
			}
			if white == 0 {
				t.Errorf("size %d, %q: the label drew nothing", size, label)
				continue
			}
			if left < 1 || right > size-2 || top < 1 || bottom > size-2 {
				t.Errorf("size %d, %q: the label's ink is at x %d to %d, y %d to %d, outside the disc's square", size, label, left, right, top, bottom)
			}
			// The label is centered, to within 1 pixel and a glyph's own
			// side bearings.
			if d := (left + right + 1) - size; d < -3 || d > 3 {
				t.Errorf("size %d, %q: the label's ink is at x %d to %d, off the middle", size, label, left, right)
			}
		}
	}
}

func TestBadgePNG(t *testing.T) {
	b, err := badgePNG("7", 16)
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	if got := img.Bounds().Dx(); got != 16 {
		t.Errorf("the badge is %d pixels wide, want 16", got)
	}
}
