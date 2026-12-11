package main

import (
	"bytes"
	_ "embed"
	"image"
	"image/color"
	"image/png"
	"math"
)

//go:embed assets/light.png
var workbenchLightPNG []byte

//go:embed assets/dark.png
var workbenchDarkPNG []byte

var bitmapMarks = map[string][]byte{
	"workbench":      workbenchLightPNG,
	"workbench-dark": workbenchDarkPNG,
}

func isBitmapVariant(variant string) bool {
	_, ok := bitmapMarks[variant]
	return ok
}

func drawBitmap(size int, variant string, fullSlot bool) *image.RGBA {
	raw := bitmapMarks[variant]
	src, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		panic(err)
	}
	if fullSlot {
		img := resizeArea(src, size)
		sharpenBitmapForSize(img, size)
		rad := float32(size) * radius / (grid - 2*inset)
		clip(img, 0, rad)
		return img
	}
	s := float32(size) / grid
	ins := inset * s
	inner := max(1, int(math.Round(float64(size)-2*float64(ins))))
	scaled := resizeArea(src, inner)
	sharpenBitmapForSize(scaled, inner)
	out := image.NewRGBA(image.Rect(0, 0, size, size))
	off := int(math.Round(float64(ins)))
	for y := 0; y < inner; y++ {
		dy := y + off
		if dy < 0 || dy >= size {
			continue
		}
		for x := 0; x < inner; x++ {
			dx := x + off
			if dx < 0 || dx >= size {
				continue
			}
			out.SetRGBA(dx, dy, scaled.RGBAAt(x, y))
		}
	}
	clip(out, ins, radius*s)
	return out
}

// resizeArea downscales src to a size x size RGBA image using box-filter area
// averaging so small Windows shell icons (16-48px) stay crisp without ringing.
func resizeArea(src image.Image, size int) *image.RGBA {
	b := src.Bounds()
	sw, sh := b.Dx(), b.Dy()
	out := image.NewRGBA(image.Rect(0, 0, size, size))
	if size <= 0 || sw <= 0 || sh <= 0 {
		return out
	}
	// Pre-extract RGBA for fast inner loop.
	rgba := image.NewRGBA(image.Rect(0, 0, sw, sh))
	for y := 0; y < sh; y++ {
		for x := 0; x < sw; x++ {
			rgba.Set(x, y, src.At(b.Min.X+x, b.Min.Y+y))
		}
	}
	scaleX := float64(sw) / float64(size)
	scaleY := float64(sh) / float64(size)
	for dy := 0; dy < size; dy++ {
		sy0 := float64(dy) * scaleY
		sy1 := float64(dy+1) * scaleY
		iy0 := int(math.Floor(sy0))
		iy1 := min(sh, int(math.Ceil(sy1)))
		for dx := 0; dx < size; dx++ {
			sx0 := float64(dx) * scaleX
			sx1 := float64(dx+1) * scaleX
			ix0 := int(math.Floor(sx0))
			ix1 := min(sw, int(math.Ceil(sx1)))
			var rSum, gSum, bSum, aSum, area float64
			for sy := iy0; sy < iy1; sy++ {
				wy := min(sy1, float64(sy+1)) - max(sy0, float64(sy))
				if wy <= 0 {
					continue
				}
				rowOff := sy * rgba.Stride
				for sx := ix0; sx < ix1; sx++ {
					wx := min(sx1, float64(sx+1)) - max(sx0, float64(sx))
					if wx <= 0 {
						continue
					}
					w := wx * wy
					off := rowOff + sx*4
					rSum += float64(rgba.Pix[off+0]) * w
					gSum += float64(rgba.Pix[off+1]) * w
					bSum += float64(rgba.Pix[off+2]) * w
					aSum += float64(rgba.Pix[off+3]) * w
					area += w
				}
			}
			if area > 0 {
				out.SetRGBA(dx, dy, color.RGBA{
					R: uint8(math.Round(rSum / area)),
					G: uint8(math.Round(gSum / area)),
					B: uint8(math.Round(bSum / area)),
					A: uint8(math.Round(aSum / area)),
				})
			}
		}
	}
	return out
}

// sharpenBitmapForSize applies a gentle 3x3 unsharp mask to small downscaled
// bitmap icons (<= 256px) so fine character line-art stays crisp in title bars
// and OS taskbars instead of washing out under area averaging.
func sharpenBitmapForSize(img *image.RGBA, size int) {
	amount := 0.0
	switch {
	case size <= 48:
		amount = 0.85
	case size <= 96:
		amount = 0.65
	case size <= 256:
		amount = 0.45
	default:
		return
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w < 3 || h < 3 {
		return
	}
	src := make([]uint8, len(img.Pix))
	copy(src, img.Pix)
	stride := img.Stride
	clamp := func(v, maxVal float64) uint8 {
		if v <= 0 {
			return 0
		}
		if v >= maxVal {
			return uint8(maxVal)
		}
		return uint8(math.Round(v))
	}
	for y := 1; y < h-1; y++ {
		for x := 1; x < w-1; x++ {
			off := y*stride + x*4
			alpha := src[off+3]
			if alpha == 0 {
				continue
			}
			maxCh := float64(alpha)
			for c := 0; c < 3; c++ {
				center := float64(src[off+c])
				blur := (float64(src[off-stride-4+c]) + 2*float64(src[off-stride+c]) + float64(src[off-stride+4+c]) +
					2*float64(src[off-4+c]) + 4*center + 2*float64(src[off+4+c]) +
					float64(src[off+stride-4+c]) + 2*float64(src[off+stride+c]) + float64(src[off+stride+4+c])) / 16.0
				img.Pix[off+c] = clamp(center+amount*(center-blur), maxCh)
			}
		}
	}
}
