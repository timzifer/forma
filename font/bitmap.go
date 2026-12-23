package font

import (
	"slices"

	"github.com/timzifer/forma/internal/be"
)

// BitmapFormat is how a Bitmap holds its pixels.
type BitmapFormat uint8

const (
	// PNG is a PNG file.
	PNG BitmapFormat = iota
	// JPEG is a JPEG file.
	JPEG
	// TIFF is a TIFF file.
	TIFF
	// Gray has rows of coverage with Depth bits for a pixel, 1, 2, 4 or 8, the
	// first in the highest bits. Rows begin at a byte if Aligned is set.
	Gray
)

// A Bitmap is a picture of a glyph.
type Bitmap struct {
	Format  BitmapFormat
	Data    []byte
	Depth   int
	Aligned bool
	// PPEM is the number of pixels of an em in the picture.
	PPEM int
	// Left and Top are where the picture is from the origin of the glyph, in
	// pixels; Top is the upper edge, or the lower one if Bottom is set.
	Left, Top int
	Bottom    bool
	// Width and Height are the size in pixels, 0 if only Data tells.
	Width, Height int
}

type bitmaps struct {
	sizes   []strike
	data    be.Data // CBDT or EBDT
	sbix    be.Data
	strikes []be.Data
	gray    bool // the pictures of sizes have no colours
}

type strike struct {
	list        be.Data
	n           int
	first, last int
	ppem, depth int
}

const maxStrikes = 256

func (b *bitmaps) init(p *program) {
	loc := p.Table("CBLC")
	b.data = p.Table("CBDT")
	if b.gray = loc == nil || b.data == nil; b.gray {
		loc, b.data = p.Table("EBLC"), p.Table("EBDT")
	}
	if b.data != nil {
		for i := range min(int(loc.U32(4)), maxStrikes, max(len(loc)-8, 0)/48) {
			r := loc[8+48*i:]
			b.sizes = append(b.sizes, strike{
				list: loc.At32(8 + 48*i), n: int(r.U32(8)), first: r.U16(40), last: r.U16(42), ppem: r.U8(45), depth: r.U8(46),
			})
		}
		slices.SortStableFunc(b.sizes, func(x, y strike) int { return x.ppem - y.ppem })
	}
	if s := p.Table("sbix"); s != nil {
		b.sbix = s
		for i := range min(int(s.U32(4)), maxStrikes) {
			if d := s.At32(8 + 4*i); d != nil {
				b.strikes = append(b.strikes, d)
			}
		}
		slices.SortStableFunc(b.strikes, func(x, y be.Data) int { return x.U16(0) - y.U16(0) })
	}
}

// HasBitmaps reports whether the font has pictures of glyphs.
func (f *Font) HasBitmaps() bool { return len(f.bitmaps.sizes) > 0 || len(f.bitmaps.strikes) > 0 }

// Bitmap returns the picture of a glyph that suits a size of ppem pixels an em:
// the smallest that is large enough, or else the largest.
func (f *Font) Bitmap(g GID, ppem int) (Bitmap, bool) {
	b := &f.bitmaps
	var best Bitmap
	found := false
	for _, d := range b.strikes {
		if p := d.U16(0); !found || best.PPEM < ppem {
			if m, ok := f.sbixPicture(d, g, 0); ok {
				m.PPEM = p
				best, found = m, true
			}
		}
	}
	for i := range b.sizes {
		if s := &b.sizes[i]; !found || best.PPEM < ppem {
			if m, ok := b.picture(s, int(g)); ok {
				m.PPEM = s.ppem
				best, found = m, true
			}
		}
	}
	return best, found
}

// extents returns the rectangle around the largest picture in colour.
func (f *Font) pictureExtents(g GID) (Rect, bool) {
	b := &f.bitmaps
	if len(b.strikes) == 0 && (len(b.sizes) == 0 || b.gray) {
		return Rect{}, false
	}
	m, ok := f.Bitmap(g, 1<<30)
	if !ok || m.PPEM == 0 || m.Width == 0 {
		return Rect{}, false
	}
	k := float32(f.upem) / float32(m.PPEM)
	top := m.Top
	if m.Bottom {
		top += m.Height
	}
	x, y := whole(float32(m.Left)*k), whole(float32(top)*k)
	return Rect{x, y - whole(float32(m.Height)*k), x + whole(float32(m.Width)*k), y}, true
}

func (f *Font) sbixPicture(d be.Data, g GID, depth int) (Bitmap, bool) {
	at := 4 + 4*int(g)
	if at+8 > len(d) || int(g) >= f.glyphs || depth > 4 {
		return Bitmap{}, false
	}
	a, b := int(d.U32(at)), int(d.U32(at+4))
	if b-a <= 8 {
		return Bitmap{}, false
	}
	p := d.Slice(a, b-a)
	m := Bitmap{Left: p.I16(0), Top: p.I16(2), Bottom: true}
	switch p.Tag(4) {
	case "png ":
		m.Format = PNG
		m.Width, m.Height = pngSize(p[8:])
	case "jpg ":
		m.Format = JPEG
	case "tiff":
		m.Format = TIFF
	case "dupe":
		return f.sbixPicture(d, GID(p.U16(8)), depth+1)
	default:
		return Bitmap{}, false
	}
	m.Data = p[8:]
	return m, true
}

func pngSize(d be.Data) (w, h int) {
	if d.Tag(12) != "IHDR" {
		return 0, 0
	}
	return int(d.U32(16)), int(d.U32(20))
}

func (b *bitmaps) picture(s *strike, g int) (Bitmap, bool) {
	if g < s.first || g > s.last {
		return Bitmap{}, false
	}
	for i := range min(s.n, len(s.list)/8) {
		first, last := s.list.U16(8*i), s.list.U16(8*i+2)
		if g < first || g > last {
			continue
		}
		t := s.list.From(int(s.list.U32(8*i + 4)))
		kind, image, base := t.U16(0), t.U16(2), int(t.U32(4))
		k := g - first
		var a, e int
		var big be.Data
		switch kind {
		case 1:
			a, e = int(t.U32(8+4*k)), int(t.U32(12+4*k))
		case 2:
			size := int(t.U32(8))
			a, e, big = k*size, (k+1)*size, t.From(12)
		case 3:
			a, e = t.U16(8+2*k), t.U16(10+2*k)
		case 4:
			for j := range min(int(t.U32(8)), len(t)/4) {
				if t.U16(12+4*j) == g {
					a, e = t.U16(14+4*j), t.U16(18+4*j)
					break
				}
			}
		case 5:
			size := int(t.U32(8))
			big = t.From(12)
			for j := range min(int(t.U32(20)), len(t)/2) {
				if t.U16(24+2*j) == g {
					a, e = j*size, (j+1)*size
					break
				}
			}
		}
		d := b.data.Slice(base+a, e-a)
		if len(d) == 0 {
			continue
		}
		m := Bitmap{Format: Gray, Depth: s.depth}
		read := func(d be.Data) {
			m.Height, m.Width = d.U8(0), d.U8(1)
			m.Left, m.Top = int(int8(d.U8(2))), int(int8(d.U8(3)))
		}
		file := func(at int) {
			m.Format = PNG
			m.Data = d.Slice(at+4, int(d.U32(at)))
			if m.Depth = 0; m.Data != nil {
				if w, h := pngSize(m.Data); w > 0 {
					m.Width, m.Height = w, h
				}
			}
		}
		switch image {
		case 1, 2:
			read(d)
			m.Data, m.Aligned = d.From(5), image == 1
		case 5:
			read(big)
			m.Data = d
		case 6, 7:
			read(d)
			m.Data, m.Aligned = d.From(8), image == 6
		case 17:
			read(d)
			file(5)
		case 18:
			read(d)
			file(8)
		case 19:
			read(big)
			file(0)
		}
		if m.Data == nil {
			continue
		}
		if m.Format == Gray {
			bits := m.Width * m.Depth
			size := (bits*m.Height + 7) / 8
			if m.Aligned {
				size = (bits + 7) / 8 * m.Height
			}
			if len(m.Data) < size {
				continue
			}
		}
		return m, true
	}
	return Bitmap{}, false
}
