// Package raster draws layouts of package forma with the rasterizer stilus.
package raster

import (
	"image"
	"image/color"
	"math"

	"github.com/timzifer/forma"
	"github.com/timzifer/forma/font"
	"github.com/timzifer/stilus"
)

// DefaultBytes is the size of each cache of a Renderer.
const DefaultBytes = 4 << 20

// A Renderer draws text. It keeps the shapes, the masks and the pictures of
// glyphs it has drawn. The zero value is ready to use. It must not be used by
// several goroutines at once; use one for each canvas.
type Renderer struct {
	// Palette is the number of the palette for glyphs in colour.
	Palette int
	// OutlineBytes, MaskBytes and ColorBytes limit the memory for shapes, for
	// masks of small glyphs and for glyphs in colour. Zero is DefaultBytes. If
	// ColorBytes is less than zero, glyphs in colour are not kept but drawn each
	// time, and exactly where they are instead of at a quarter of a pixel.
	OutlineBytes, MaskBytes, ColorBytes int
	// Fit makes small Latin, Greek and Cyrillic text sharper: baseline, x-height and the
	// height of capitals are put on whole pixels, for sizes of up to 40 pixels per em and
	// text that is not turned. Glyphs become a bit higher or lower by it, and none moves
	// sideways. It is for displays of low resolution.
	Fit bool

	masks    stilus.GlyphCache
	outlines cache[shape, *stilus.Path]
	pixels   cache[picture, *pixels]
	bitmaps  cache[shape, *bitmap]
	bold     map[weight]uint64
	zones    map[uint64]*zones
	controls []control
	ids      uint64

	outline font.Outline
	box     stilus.Path
	image   stilus.ImageShader
	paint   stilus.Paint
	painter painter
}

type shape struct {
	font uint64
	gid  font.GID
	bold float32
	fit  float32 // pixels per em that it is made for, or zero for all
}

type weight struct {
	font uint64
	bold float32
	fit  float32
}

// Page returns the matrix from the coordinates of a layout to those on the page: that of
// forma.Layout.ToPage.
func Page(l *forma.Layout) stilus.Matrix {
	if l.Writing() == forma.Horizontal {
		return stilus.Identity
	}
	return stilus.Matrix{0, 1, -1, 0, float64(l.Metrics().Height), 0}
}

// Draw draws a layout. m takes coordinates on the page to those of the canvas. The text
// of span i has the paint spans[i], and all other text the paint paint.
func (r *Renderer) Draw(c *stilus.Canvas, l *forma.Layout, m stilus.Matrix, paint *stilus.Paint, spans ...*stilus.Paint) {
	runs := l.Runs()
	m = Page(l).Mul(m)
	for i := range runs {
		run := &runs[i]
		p := paint
		if run.Span >= 0 && run.Span < len(spans) && spans[run.Span] != nil {
			p = spans[run.Span]
		}
		r.DrawRun(c, run, m, p)
	}
}

// DrawRun draws a run of a layout. m takes coordinates of the layout to those of the
// canvas; for vertical text it begins with Page.
func (r *Renderer) DrawRun(c *stilus.Canvas, run *forma.Run, m stilus.Matrix, paint *stilus.Paint) {
	if run.Font == nil || len(run.Glyphs) == 0 || !(run.Size > 0) || paint == nil {
		return
	}
	// Few glyphs go further out than this.
	d := 2 * run.Size
	if !visible(c, forma.Rect{X0: run.X - d, Y0: run.Baseline - d, X1: run.X + run.Width + d, Y1: run.Baseline + d}, m) {
		return
	}
	turn := stilus.Matrix{1 - float64(run.Squeeze), 0, 0, 1, 0, 0}
	if run.Upright {
		turn = stilus.Matrix{0, float64(run.Squeeze) - 1, 1, 0, 0, 0}
	}
	for i := range run.Glyphs {
		g := &run.Glyphs[i]
		turn[4], turn[5] = float64(g.X), float64(g.Y)
		r.DrawGlyph(c, run.Font, g.GID, run.Size, run.Embolden, run.Slant, turn.Mul(m), paint)
	}
}

func visible(c *stilus.Canvas, b forma.Rect, m stilus.Matrix) bool {
	lo, hi := [2]float64{math.Inf(1), math.Inf(1)}, [2]float64{math.Inf(-1), math.Inf(-1)}
	for i := range 4 {
		x, y := b.X0, b.Y0
		if i&1 != 0 {
			x = b.X1
		}
		if i&2 != 0 {
			y = b.Y1
		}
		u, v := m.Apply(float64(x), float64(y))
		lo[0], lo[1], hi[0], hi[1] = min(lo[0], u), min(lo[1], v), max(hi[0], u), max(hi[1], v)
	}
	clip := c.Clip()
	return !(hi[0] < float64(clip.Min.X) || lo[0] > float64(clip.Max.X) || hi[1] < float64(clip.Min.Y) || lo[1] > float64(clip.Max.Y))
}

// DrawGlyph draws a glyph with its origin at 0, 0 of m. embolden and slant are
// as in forma.Style. Nothing is drawn unless size is more than zero.
func (r *Renderer) DrawGlyph(c *stilus.Canvas, f *font.Font, g font.GID, size, embolden, slant float32, m stilus.Matrix, paint *stilus.Paint) {
	if f == nil || !(size > 0) || paint == nil {
		return
	}
	if f.HasColor() && r.color(c, f, g, size, slant, m, paint) {
		return
	}
	key := shape{f.ID(), g, embolden, 0}
	if r.Fit {
		key.fit, m = r.fits(f, g, size, m)
	}
	path := r.path(f, key)
	if path == nil {
		if f.HasBitmaps() {
			r.bitmap(c, f, g, size, slant, m, paint)
		}
		return
	}
	if len(path.Points) == 0 {
		return
	}
	s := float64(size)
	r.masks.MaxBytes = r.MaskBytes
	r.masks.FillGlyph(c, r.id(key), int32(g), path, stilus.Matrix{s, 0, float64(slant) * s, -s, 0, 0}.Mul(m), paint)
}

// id returns a number for a font and how bold it is made.
func (r *Renderer) id(k shape) uint64 {
	if k.bold == 0 && k.fit == 0 {
		return k.font << 1
	}
	w := weight{k.font, k.bold, k.fit}
	id, ok := r.bold[w]
	if !ok {
		if r.bold == nil || len(r.bold) >= 256 {
			r.bold = map[weight]uint64{}
		}
		r.ids++
		id = r.ids<<1 | 1
		r.bold[w] = id
	}
	return id
}

// path returns the shape of a glyph from the cache.
func (r *Renderer) path(f *font.Font, key shape) *stilus.Path {
	path, ok := r.outlines.get(key)
	if !ok {
		path = r.shape(f, key.gid, key.bold, key.fit)
		size := 96
		if path != nil {
			size += 8*cap(path.Points) + cap(path.Verbs)
		}
		r.outlines.put(key, path, size, r.OutlineBytes)
	}
	return path
}

// shape returns the outline of a glyph for an em of 1, as the cache for masks
// wants it, or nil if there is none.
func (r *Renderer) shape(f *font.Font, g font.GID, bold, fit float32) *stilus.Path {
	if !f.Outline(&r.outline, g) {
		return nil
	}
	if fit != 0 {
		r.fit(f, fit)
	}
	if bold != 0 {
		r.outline.Embolden(bold * float32(f.UnitsPerEm()))
	}
	p := &stilus.Path{Verbs: make([]stilus.Verb, 0, len(r.outline.Ops)), Points: make([]stilus.Point, 0, len(r.outline.Points))}
	Append(p, &r.outline)
	scale := 1 / float32(f.UnitsPerEm())
	for i := range p.Points {
		p.Points[i].X *= scale
		p.Points[i].Y *= scale
	}
	return p
}

// Append adds an outline to a path. Its y goes upwards, as in the font.
func Append(dst *stilus.Path, o *font.Outline) {
	pts := o.Points
	for _, op := range o.Ops {
		switch op {
		case font.MoveTo:
			dst.MoveTo(pts[0].X, pts[0].Y)
			pts = pts[1:]
		case font.LineTo:
			dst.LineTo(pts[0].X, pts[0].Y)
			pts = pts[1:]
		case font.QuadTo:
			dst.QuadTo(pts[0].X, pts[0].Y, pts[1].X, pts[1].Y)
			pts = pts[2:]
		case font.CubicTo:
			dst.CubicTo(pts[0].X, pts[0].Y, pts[1].X, pts[1].Y, pts[2].X, pts[2].Y)
			pts = pts[3:]
		case font.Close:
			dst.Close()
		}
	}
}

// A picture is what makes a coloured glyph look different.
type picture struct {
	shape
	palette int
	text    color.RGBA
	m       [4]float32
	x, y    uint8 // quarters of a pixel
}

// pixels is a coloured glyph as it is seen on the canvas. The texture is nil if
// there is nothing to see.
type pixels struct {
	at   image.Point
	w, h int
	t    *stilus.Texture
}

// maxEm is the size in pixels up to which coloured glyphs are kept as pixels.
const maxEm = 160

// color draws a glyph in its own colours. It returns false if it has none.
func (r *Renderer) color(c *stilus.Canvas, f *font.Font, g font.GID, size, slant float32, m stilus.Matrix, paint *stilus.Paint) bool {
	painted := f.HasPaint(g)
	if !painted {
		if b := r.decode(f, g, size, m); b == nil || b.mask {
			return false
		}
	}
	// The colour of the text without how much it lets through.
	text, alpha := color.RGBA{A: 255}, uint8(255)
	if paint.Shader == nil {
		if alpha = paint.Color.A; alpha == 0 {
			return true
		}
		u := func(v uint8) uint8 { return uint8(min((int(v)*255+int(alpha)/2)/int(alpha), 255)) }
		text = color.RGBA{u(paint.Color.R), u(paint.Color.G), u(paint.Color.B), 255}
	}
	s := float64(size) / float64(f.UnitsPerEm())
	gm := stilus.Matrix{s, 0, float64(slant) * s, -s, 0, 0}.Mul(m)
	em := float64(size) * max(math.Hypot(m[0], m[1]), math.Hypot(m[2], m[3]))
	if !(em < 1e6) || math.IsNaN(m[4]+m[5]) || math.Abs(m[4]) > 1e8 || math.Abs(m[5]) > 1e8 {
		return true
	}
	if em > maxEm || r.ColorBytes < 0 {
		if alpha == 255 {
			r.pictureOn(c, f, g, size, slant, m, gm, text, painted)
			return true
		}
		clip := c.Clip()
		if clip.Empty() {
			return true
		}
		layer := image.NewRGBA(clip)
		r.pictureOn(stilus.NewCanvas(layer), f, g, size, slant, m, gm, text, painted)
		c.Fill(r.rect(clip), stilus.Identity, stilus.NonZero, &stilus.Paint{Shader: &stilus.LayerShader{Src: layer, Alpha: alpha}})
		return true
	}

	qx, qy := math.Floor(gm[4]*4+0.5), math.Floor(gm[5]*4+0.5)
	x, y := math.Floor(qx/4), math.Floor(qy/4)
	key := picture{shape: shape{font: f.ID(), gid: g}, palette: r.Palette, text: text, x: uint8(qx - 4*x), y: uint8(qy - 4*y)}
	for i := range key.m {
		key.m[i] = float32(gm[i])
	}
	px, ok := r.pixels.get(key)
	if !ok {
		gm[4], gm[5] = float64(key.x)/4, float64(key.y)/4
		m[4], m[5] = gm[4], gm[5]
		px = r.render(f, g, size, slant, m, gm, em, text, painted)
		size := 256
		if px.t != nil {
			size += px.t.Base().Bytes()
		}
		r.pixels.put(key, px, size, r.ColorBytes)
	}
	if px.t == nil {
		return true
	}
	at := px.at.Add(image.Pt(int(x), int(y)))
	area := image.Rect(at.X, at.Y, at.X+px.w, at.Y+px.h)
	if r.image.Reset(); r.image.SetImage(px.t, stilus.Translate(float64(at.X), float64(at.Y)), false, alpha) {
		r.paint = stilus.Paint{Shader: &r.image}
		c.Fill(r.rect(area), stilus.Identity, stilus.NonZero, &r.paint)
	}
	return true
}

func (r *Renderer) rect(b image.Rectangle) *stilus.Path {
	r.box.Reset()
	r.box.Rect(float32(b.Min.X), float32(b.Min.Y), float32(b.Dx()), float32(b.Dy()))
	return &r.box
}

// render draws a coloured glyph on its own and cuts it to what is not empty.
func (r *Renderer) render(f *font.Font, g font.GID, size, slant float32, m, gm stilus.Matrix, em float64, text color.RGBA, painted bool) *pixels {
	n := int(math.Ceil(em))
	// Two ems each way are room enough.
	img := image.NewRGBA(image.Rect(-n-2, -2*n-2, 3*n+2, n+2))
	r.pictureOn(stilus.NewCanvas(img), f, g, size, slant, m, gm, text, painted)
	ink := image.Rectangle{}
	for y := img.Rect.Min.Y; y < img.Rect.Max.Y; y++ {
		row := img.Pix[img.PixOffset(img.Rect.Min.X, y):][:img.Rect.Dx()*4]
		lo, hi := -1, 0
		for x := 3; x < len(row); x += 4 {
			if row[x] != 0 {
				if hi = x/4 + 1; lo < 0 {
					lo = x / 4
				}
			}
		}
		if lo >= 0 {
			ink = ink.Union(image.Rect(img.Rect.Min.X+lo, y, img.Rect.Min.X+hi, y+1))
		}
	}
	if ink.Empty() {
		return &pixels{}
	}
	p := stilus.Plane{W: ink.Dx(), H: ink.Dy(), Stride: ink.Dx(), Pix32: make([]uint32, 0, ink.Dx()*ink.Dy())}
	for y := ink.Min.Y; y < ink.Max.Y; y++ {
		for x := ink.Min.X; x < ink.Max.X; x++ {
			p.Pix32 = append(p.Pix32, stilus.PackRGBA(img.RGBAAt(x, y)))
		}
	}
	return &pixels{at: ink.Min, w: p.W, h: p.H, t: stilus.NewTexture(p)}
}

func (r *Renderer) pictureOn(c *stilus.Canvas, f *font.Font, g font.GID, size, slant float32, m, gm stilus.Matrix, text color.RGBA, painted bool) {
	if painted {
		p := &r.painter
		p.begin(r, c, f, gm, text)
		f.Paint(g, r.Palette, p)
		p.end()
		return
	}
	r.bitmap(c, f, g, size, slant, m, &stilus.Paint{Color: text})
}

// cache keeps values in two generations: what is used moves to the young one,
// and when that has half of the memory, the old one is dropped.
type cache[K comparable, V any] struct {
	young, old map[K]entry[V]
	size       int
}

type entry[V any] struct {
	v    V
	size int
}

func (c *cache[K, V]) get(k K) (v V, ok bool) {
	e, ok := c.young[k]
	if !ok {
		if e, ok = c.old[k]; ok {
			c.add(k, e)
		}
	}
	return e.v, ok
}

func (c *cache[K, V]) put(k K, v V, size, budget int) {
	if budget <= 0 {
		budget = DefaultBytes
	}
	if size > budget/2 {
		return
	}
	if c.young == nil || c.size+size > budget/2 {
		if c.old == nil {
			c.old = map[K]entry[V]{}
		}
		if c.young == nil {
			c.young = map[K]entry[V]{}
		}
		c.young, c.old = c.old, c.young
		clear(c.young)
		c.size = 0
	}
	c.add(k, entry[V]{v, size})
}

func (c *cache[K, V]) add(k K, e entry[V]) {
	c.young[k] = e
	c.size += e.size
}
