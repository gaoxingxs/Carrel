package main

import (
	"image"
	imagedraw "image/draw"
	"math"
)

// Windows already spaces icons in the taskbar and Explorer. Render the tile
// at its full slot size, removing the inset used by the other platforms.
// Draw at the larger vector size before cropping; no bitmap upscaling blurs
// the small, pixel-snapped marks. Colors, corners and shadows stay the same.
func windowsIcon(size int, variant string) *image.RGBA {
	if isBitmapVariant(variant) {
		return drawBitmap(size, variant, true)
	}
	padding := int(math.Round(float64(size) * inset / (grid - 2*inset)))
	padded := size + 2*padding
	var source *image.RGBA
	if l, ok := layered[variant]; ok && size <= hintedUpTo {
		source = l.hinted(padded)
	} else {
		source = draw(padded, variant)
	}
	out := image.NewRGBA(image.Rect(0, 0, size, size))
	imagedraw.Draw(out, out.Bounds(), source, image.Pt(padding, padding), imagedraw.Src)
	return out
}
