// Package font reads TrueType and OpenType fonts: characters, metrics,
// outlines, colours and variations. It also reads the bare CFF and Type 1
// programs that PDF files embed, and makes subsets of fonts.
//
// A damaged font gives wrong or missing glyphs, never a panic, and the work and
// memory for one glyph are bounded.
package font

import (
	"errors"
	"math"
	"sync/atomic"

	"github.com/timzifer/forma/internal/be"
)

// GID is the number of a glyph in a font. Glyph 0 is shown for what a font does
// not have.
type GID uint16

// A Font is one font program, for a variable font at one position of its axes.
// It does not change and may be used by several goroutines at once.
type Font struct {
	*program
	id     uint64
	coords []int16 // normalized, 2.14; nil at the default position
	user   []float32
	adv    []float32 // scalars of the regions of HVAR
	vadv   []float32
	mvar   []float32
	gvars  []float32 // scalars of the shared tuples of gvar
	colr   []float32 // of the store of COLR
	cff2   []float32

	metrics Metrics

	// attach keeps what the shaper derives from the font.
	attach atomic.Value
}

// program is what all positions of a variable font share.
type program struct {
	data   be.Data
	tables []table
	whole  bool // data is this font alone

	upem       int
	glyphs     int
	cmap       cmap
	hmtx       be.Data
	hlong      int
	vmtx       be.Data
	vlong      int
	loca       be.Data
	long       bool // offsets of loca
	glyf       be.Data
	gvar       gvar
	cff        *cffFont
	t1         *type1
	bare       *bare // of a font without tables
	names      naming
	vorg       be.Data
	hvar       deltaMap
	vvar       deltaMap
	vvarOrigin be.Data
	mvarT      be.Data
	mvarS      store
	axes       []Axis
	named      []NamedInstance
	color      color
	bitmaps    bitmaps
}

type table struct {
	tag  uint32
	data be.Data
}

var ids atomic.Uint64

const maxFonts = 1024

var (
	errFormat  = errors.New("font: not a TrueType or OpenType font (package woff unpacks WOFF)")
	errDamaged = errors.New("font: the font is damaged")
	errNotCFF  = errors.New("font: not a CFF program")
	errNotT1   = errors.New("font: not a Type 1 program")
)

// Parse reads the first font of a TrueType or OpenType file. The font keeps
// data, which must not change.
func Parse(data []byte) (*Font, error) {
	offs, err := offsets(data)
	if err != nil {
		return nil, err
	}
	return parse(data, offs[0], len(offs) == 1)
}

// ParseCollection reads all fonts of a file.
func ParseCollection(data []byte) ([]*Font, error) {
	offs, err := offsets(data)
	if err != nil {
		return nil, err
	}
	var out []*Font
	for _, off := range offs {
		f, err := parse(data, off, len(offs) == 1)
		if err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, nil
}

func offsets(data []byte) ([]int, error) {
	d := be.Data(data)
	if d.Tag(0) != "ttcf" {
		return []int{0}, nil
	}
	n := int(d.U32(8))
	if n <= 0 || n > maxFonts || 12+4*n > len(d) {
		return nil, errDamaged
	}
	out := make([]int, n)
	for i := range out {
		out[i] = int(d.U32(12 + 4*i))
	}
	return out, nil
}

func tag(s string) uint32 {
	return uint32(s[0])<<24 | uint32(s[1])<<16 | uint32(s[2])<<8 | uint32(s[3])
}

func parse(data []byte, off int, whole bool) (*Font, error) {
	d := be.Data(data)
	switch d.Tag(off) {
	case "\x00\x01\x00\x00", "OTTO", "true", "typ1":
	default:
		return nil, errFormat
	}
	p := &program{data: d, whole: whole}
	n := d.U16(off + 4)
	if off+12+16*n > len(d) {
		return nil, errDamaged
	}
	for i := range n {
		e := off + 12 + 16*i
		at, size := int(d.U32(e+8)), int(d.U32(e+12))
		if at > len(d) {
			continue
		}
		// Some fonts state a length beyond the end of the file.
		p.tables = append(p.tables, table{d.U32(e), d.Slice(at, min(size, len(d)-at))})
	}
	head := p.Table("head")
	if len(head) < 54 {
		// Fonts with bitmaps only may have their own.
		if head = p.Table("bhed"); len(head) < 54 {
			return nil, errDamaged
		}
	}
	p.upem = head.U16(18)
	if p.upem < 16 || p.upem > 16384 {
		p.upem = 1000
	}
	p.long = head.U16(50) != 0
	p.glyphs = p.Table("maxp").U16(4)
	if p.glyphs == 0 {
		return nil, errDamaged
	}
	p.hmtx, p.hlong = p.Table("hmtx"), p.Table("hhea").U16(34)
	p.vmtx, p.vlong = p.Table("vmtx"), p.Table("vhea").U16(34)
	p.hlong = min(p.hlong, len(p.hmtx)/4)
	p.vlong = min(p.vlong, len(p.vmtx)/4)
	p.loca, p.glyf = p.Table("loca"), p.Table("glyf")
	p.vorg = p.Table("VORG")
	p.cmap.init(p.Table("cmap"), p.Table("OS/2"))
	p.readAxes()
	if len(p.glyf) == 0 || p.loca == nil {
		p.glyf = nil
		if t := p.Table("CFF2"); t != nil {
			p.cff = readCFF(t, true, p.glyphs)
		}
		if t := p.Table("CFF "); t != nil && p.cff == nil {
			p.cff = readCFF(t, false, p.glyphs)
		}
	}
	if len(p.axes) > 0 {
		p.hvar.init(p.Table("HVAR"), 4)
		p.vvar.init(p.Table("VVAR"), 4)
		p.vvarOrigin = p.Table("VVAR").At32(20)
		p.gvar.init(p.Table("gvar"), len(p.axes), p.glyphs)
		p.mvarT = p.Table("MVAR")
		p.mvarS = readStore(p.mvarT.At16(10))
	}
	p.color.init(p)
	p.bitmaps.init(p)
	f := &Font{program: p, id: ids.Add(1)}
	f.readMetrics()
	return f, nil
}

// Table returns a table of the font, or nil. It must not be changed.
func (p *program) Table(name string) be.Data {
	t := tag(name)
	for i := range p.tables {
		if p.tables[i].tag == t && len(p.tables[i].data) > 0 {
			return p.tables[i].data
		}
	}
	return nil
}

// ID returns a number that no other font in this process has, not even another
// position of the same variable font. It serves as a key for caches.
func (f *Font) ID() uint64 { return f.id }

// Data returns the file the font was read from, or nil if the file has other
// fonts too. It must not be changed.
func (f *Font) Data() []byte {
	if !f.whole {
		return nil
	}
	return f.data
}

// UnitsPerEm returns the units of an em, in which the font measures.
func (f *Font) UnitsPerEm() int { return f.upem }

// NumGlyphs returns the number of glyphs.
func (f *Font) NumGlyphs() int { return f.glyphs }

// HasOutlines reports whether the font has shapes for its glyphs, and not only
// pictures.
func (f *Font) HasOutlines() bool { return f.CFF() || len(f.glyf) > 0 }

// CFF reports whether the outlines are of PostScript kind, with cubic curves.
func (f *Font) CFF() bool { return f.cff != nil || f.t1 != nil }

// Attachment returns what make made for the font the first time. It lets a
// package that uses fonts keep something with each of them; only package
// shaping does.
func (f *Font) Attachment(make func() any) any {
	if v := f.attach.Load(); v != nil {
		return v
	}
	v := make()
	if f.attach.CompareAndSwap(nil, v) {
		return v
	}
	return f.attach.Load()
}

// Advance returns the width of a glyph in units.
func (f *Font) Advance(g GID) int {
	if int(g) >= f.glyphs {
		return 0
	}
	if f.bare != nil {
		return f.bare.advance(f, g)
	}
	if f.hlong == 0 {
		if f.hmtx == nil {
			return f.upem / 2
		}
		return 0
	}
	i := min(int(g), f.hlong-1)
	a := int(f.hmtx[4*i])<<8 | int(f.hmtx[4*i+1])
	if f.coords != nil {
		a = max(a+f.advanceDelta(g), 0)
	}
	return a
}

func (f *Font) advanceDelta(g GID) int {
	if f.hvar.ok {
		return round(f.hvar.delta(int(g), f.adv))
	}
	if f.gvar.data != nil {
		o := Outline{phantomOnly: true}
		f.glyphPoints(&o, g)
		return round(o.phantom[1].X-o.phantom[0].X) - f.defaultAdvance(g)
	}
	return 0
}

func (f *Font) defaultAdvance(g GID) int {
	if f.hlong == 0 {
		return 0
	}
	return f.hmtx.U16(4 * min(int(g), f.hlong-1))
}

// bearing returns the left side bearing in hmtx.
func bearing(t be.Data, long int, g GID) int {
	if int(g) < long {
		return t.I16(4*int(g) + 2)
	}
	return t.I16(4*long + 2*(int(g)-long))
}

// VAdvance returns the height of a glyph in vertical text in units, a positive
// number.
func (f *Font) VAdvance(g GID) int {
	if f.vlong == 0 {
		return int(f.metrics.Ascent - f.metrics.Descent)
	}
	a := f.vmtx.U16(4 * min(int(g), f.vlong-1))
	if f.coords != nil {
		if f.vvar.ok {
			a = max(a+round(f.vvar.delta(int(g), f.vadv)), 0)
		} else if f.gvar.data != nil {
			o := Outline{phantomOnly: true}
			f.glyphPoints(&o, g)
			a = max(round(o.phantom[2].Y-o.phantom[3].Y), 0)
		}
	}
	return a
}

// VOrigin returns the point of a glyph that stands on the baseline of vertical
// text. o is memory to work with.
func (f *Font) VOrigin(o *Outline, g GID) (x, y int) {
	x = f.Advance(g) / 2
	if len(f.vorg) >= 8 {
		y = f.vorg.I16(4)
		lo, hi := 0, f.vorg.Count(6, 8, 4)
		for lo < hi {
			m := (lo + hi) / 2
			if f.vorg.U16(8+4*m) < int(g) {
				lo = m + 1
			} else {
				hi = m
			}
		}
		if f.vorg.U16(8+4*lo) == int(g) && lo < f.vorg.Count(6, 8, 4) {
			y = f.vorg.I16(10 + 4*lo)
		}
		if f.coords != nil && f.vvar.ok && f.vvarOrigin != nil {
			outer, inner := MapDelta(f.vvarOrigin, int(g))
			y += round(f.vvar.store.delta(outer, inner, f.vadv))
		}
		return x, y
	}
	if f.vlong > 0 && len(f.loca) > 0 && f.cff == nil {
		o.phantomOnly = true
		f.glyphPoints(o, g)
		return x, round(o.phantom[2].Y)
	}
	if b, ok := f.Extents(o, g); ok {
		adv := int(f.metrics.Ascent - f.metrics.Descent)
		return x, int(b.Y1) + (adv-int(b.Y1-b.Y0))>>1
	}
	return x, int(f.metrics.Ascent)
}

func round(v float32) int { return int(math.Floor(float64(v) + 0.5)) }
