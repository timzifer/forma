package raster

import (
	"bytes"
	"image"
	"image/draw"
	"image/jpeg"
	"image/png"
	"math"

	"github.com/timzifer/forma/font"
	"github.com/timzifer/stilus"
)

// maxSide limits the size of a picture in a font, in pixels each way.
const maxSide = 1024

// A bitmap is a picture from a font, in the coordinates of an em of one pixel.
type bitmap struct {
	t    *stilus.Texture
	mask bool // only shows where the text is
	m    stilus.Matrix
	w, h int
}

// decode returns the picture of a glyph that suits a size, or nil.
func (r *Renderer) decode(f *font.Font, g font.GID, size float32, m stilus.Matrix) *bitmap {
	if !f.HasBitmaps() {
		return nil
	}
	ppem := math.Ceil(float64(size) * max(math.Hypot(m[0], m[1]), math.Hypot(m[2], m[3])))
	if !(ppem > 1) {
		ppem = 1
	}
	b, ok := f.Bitmap(g, int(min(ppem, 1<<14)))
	if !ok || b.PPEM <= 0 {
		return nil
	}
	key := shape{f.ID(), g, float32(b.PPEM), 0}
	out, ok := r.bitmaps.get(key)
	if !ok {
		out = read(&b)
		size := 128
		if out != nil {
			size += 2 * out.t.Base().Bytes() // its smaller versions as well
		}
		r.bitmaps.put(key, out, size, r.ColorBytes)
	}
	return out
}

func read(b *font.Bitmap) *bitmap {
	var p stilus.Plane
	switch b.Format {
	case font.PNG, font.JPEG:
		config, decode := png.DecodeConfig, png.Decode
		if b.Format == font.JPEG {
			config, decode = jpeg.DecodeConfig, jpeg.Decode
		}
		c, err := config(bytes.NewReader(b.Data))
		if err != nil || c.Width < 1 || c.Height < 1 || c.Width > maxSide || c.Height > maxSide {
			return nil
		}
		src, err := decode(bytes.NewReader(b.Data))
		if err != nil {
			return nil
		}
		img := image.NewRGBA(image.Rect(0, 0, c.Width, c.Height))
		draw.Draw(img, img.Rect, src, src.Bounds().Min, draw.Src)
		p = stilus.Plane{W: c.Width, H: c.Height, Stride: c.Width, Pix32: make([]uint32, 0, c.Width*c.Height)}
		for y := range c.Height {
			for x := range c.Width {
				p.Pix32 = append(p.Pix32, stilus.PackRGBA(img.RGBAAt(x, y)))
			}
		}
	case font.Gray:
		if b.Width < 1 || b.Height < 1 || b.Width > maxSide || b.Height > maxSide {
			return nil
		}
		p = stilus.Plane{Kind: stilus.PlaneIndex, W: b.Width, H: b.Height, Stride: b.Width, Pix8: make([]uint8, 0, b.Width*b.Height), Pal: stilus.AlphaPalette}
		at := 0 // in bits
		for range b.Height {
			for range b.Width {
				v := 0
				if at/8 < len(b.Data) {
					v = int(b.Data[at/8]) >> (8 - b.Depth - at%8) & (1<<b.Depth - 1)
				}
				p.Pix8 = append(p.Pix8, uint8(v*255/(1<<b.Depth-1)))
				at += b.Depth
			}
			if b.Aligned {
				at = (at + 7) &^ 7
			}
		}
	default:
		return nil
	}
	k := 1 / float64(b.PPEM)
	top := b.Top
	if b.Bottom {
		top += p.H
	}
	return &bitmap{t: stilus.NewTexture(p), mask: b.Format == font.Gray, w: p.W, h: p.H,
		m: stilus.Matrix{k, 0, 0, k, float64(b.Left) * k, -float64(top) * k}}
}

// bitmap draws a glyph that is a picture.
func (r *Renderer) bitmap(c *stilus.Canvas, f *font.Font, g font.GID, size, slant float32, m stilus.Matrix, paint *stilus.Paint) {
	b := r.decode(f, g, size, m)
	if b == nil {
		return
	}
	s := float64(size)
	to := b.m.Mul(stilus.Matrix{s, 0, -float64(slant) * s, s, 0, 0}).Mul(m)
	r.box.Reset()
	r.box.Rect(0, 0, float32(b.w), float32(b.h))
	r.image.Reset()
	if b.mask {
		// With a shader for the text there is no mask; it stays black.
		r.image.SetColor(stilus.PackRGBA(paint.Color))
		if paint.Shader != nil {
			r.image.SetColor(stilus.PackRGBA(black))
		}
		if !r.image.SetMask(b.t, to, true) {
			return
		}
	} else if !r.image.SetImage(b.t, to, true, 255) {
		return
	}
	r.paint = stilus.Paint{Shader: &r.image}
	c.Fill(&r.box, to, stilus.NonZero, &r.paint)
}
