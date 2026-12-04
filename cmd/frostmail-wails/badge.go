package main

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math"
	"strconv"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

// The count on the taskbar (desktop_windows.go) is a picture the shell
// draws: Windows takes an icon to lay over the app's taskbar button, and
// gives no way to hand it a number.

// badgeLabel is what the badge says for a count: the count itself up to
// 99, "99+" above, and "" for none.
func badgeLabel(n int64) string {
	switch {
	case n <= 0:
		return ""
	case n > 99:
		return "99+"
	}
	return strconv.FormatInt(n, 10)
}

// badgeColor is the badge's fill: the red of the unread counts a taskbar
// shows, with white text on it.
var badgeColor = color.RGBA{R: 0xd9, G: 0x2d, B: 0x20, A: 0xff}

// badgeImage draws a count's badge, size pixels square: a filled disc
// with the label in white, in a face that is part of the program (Go
// Bold), so it looks the same on every machine. The label is as large as
// fits the disc.
func badgeImage(label string, size int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, size, size))
	// The disc, with its edge smoothed over 1 pixel.
	c := float64(size) / 2
	for y := range size {
		for x := range size {
			dx, dy := float64(x)+0.5-c, float64(y)+0.5-c
			d := c - math.Sqrt(dx*dx+dy*dy)
			switch {
			case d >= 1:
				img.SetRGBA(x, y, badgeColor)
			case d > 0:
				a := uint8(d * 255)
				img.SetRGBA(x, y, color.RGBA{
					R: uint8(uint16(badgeColor.R) * uint16(a) / 255),
					G: uint8(uint16(badgeColor.G) * uint16(a) / 255),
					B: uint8(uint16(badgeColor.B) * uint16(a) / 255),
					A: a,
				})
			}
		}
	}
	if label == "" {
		return img
	}
	parsed, err := opentype.Parse(gobold.TTF)
	if err != nil {
		return img
	}
	// 1 character fills most of the disc; 3 must share its width.
	points := float64(size) * []float64{0.72, 0.62, 0.46}[min(len(label), 3)-1]
	face, err := opentype.NewFace(parsed, &opentype.FaceOptions{Size: points, DPI: 72, Hinting: font.HintingFull})
	if err != nil {
		return img
	}
	defer face.Close()
	d := font.Drawer{Dst: img, Src: image.NewUniform(color.White), Face: face}
	bounds, _ := d.BoundString(label)
	width := bounds.Max.X - bounds.Min.X
	height := bounds.Max.Y - bounds.Min.Y
	d.Dot = fixed.Point26_6{
		X: (fixed.I(size)-width)/2 - bounds.Min.X,
		Y: (fixed.I(size)-height)/2 - bounds.Min.Y,
	}
	d.DrawString(label)
	return img
}

// badgePNG is a count's badge as a PNG file's bytes, which Windows makes
// an icon of.
func badgePNG(label string, size int) ([]byte, error) {
	var out bytes.Buffer
	if err := png.Encode(&out, badgeImage(label, size)); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
