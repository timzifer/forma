package forma

import (
	"slices"
	"unicode/utf8"

	"github.com/timzifer/forma/internal/ucd"
	"github.com/timzifer/forma/segment"
	"github.com/timzifer/forma/shaping"
)

// A side says where a mark of Chinese and Japanese text, which is an em wide, has its
// empty half, and what other characters do to one next to them.
type side uint8

const (
	neither    side = iota
	opens           // the empty half is in front
	closes          // the empty half is behind
	centred         // it is empty on both sides, or all of it
	openNarrow      // is not an em wide
	closeNarrow
)

// half is what the feature halt of a font does to a character: by how much it is
// narrower, and how much of that is in front, in units of the font.
type half struct{ by, front int64 }

type halfKey struct {
	font     uint64
	r        rune
	upright  bool
	language string
}

// A trim is a character that loses its empty half.
type trim struct {
	start int32
	side  side
	by    float64
}

var (
	halt = shaping.MakeTag("halt")
	vhal = shaping.MakeTag("vhal")
	// With these features, a style looks after the space itself.
	spacing = [...]shaping.Tag{halt, vhal, shaping.MakeTag("palt"), shaping.MakeTag("vpal"), shaping.MakeTag("chws"), shaping.MakeTag("vchw")}
)

// halfWidth reports whether a character is one of those that can lose half of their em.
func halfWidth(r rune) bool {
	switch {
	case r < 0x2018 || r > 0x201D && r < 0x3001 || r > 0xFF60:
		return false
	case r <= 0x201D:
		return r <= 0x2019 || r >= 0x201C
	case r <= 0x3002 || r == '，' || r == '．' || r == '：' || r == '；':
		return true
	}
	c := ucd.Lookup(r).Category
	return c == ucd.Ps || c == ucd.Pe
}

// half returns what a font has for a character of an item.
func (e *Engine) half(it *item, r rune) half {
	st := &e.l.styles[it.style]
	k := halfKey{it.font.ID(), r, it.stance == upright, st.Language}
	h, ok := e.halves[k]
	if ok {
		return h
	}
	if e.halves == nil || len(e.halves) >= 1024 {
		e.halves = map[halfKey]half{}
	}
	var buf [utf8.UTFMax]byte
	in := shaping.Input{Font: it.font, Text: string(buf[:utf8.EncodeRune(buf[:], r)]), Script: shaping.MakeTag(it.script.Tag()), Language: st.Language}
	tag := halt
	if k.upright {
		in.Direction, tag = shaping.TTB, vhal
	}
	k.language = string([]byte(k.language)) // it can be a part of something large
	n := len(e.arena)
	e.arena = e.shaper.Shape(e.arena, &in)
	m := len(e.arena)
	in.Features = []shaping.Feature{{Tag: tag, Value: 1}}
	e.arena = e.shaper.Shape(e.arena, &in)
	if a, b := e.arena[n:m], e.arena[m:]; len(a) == 1 && len(b) == 1 {
		h.by, h.front = it.advance(&a[0])-it.advance(&b[0]), int64(a[0].XOffset-b[0].XOffset)
		if k.upright {
			h.front = int64(b[0].YOffset - a[0].YOffset)
		}
	}
	if h.by <= 0 {
		h = half{}
	}
	e.arena = e.arena[:n]
	e.halves[k] = h
	return h
}

// sideOf returns the side of a character, and how much it can lose.
func (e *Engine) sideOf(it *item, r rune) (side, float64) {
	c := ucd.Lookup(r).Category
	if !halfWidth(r) {
		switch {
		case r == '・' || r == 0x3000:
			return centred, 0
		case c == ucd.Ps:
			return openNarrow, 0
		case c == ucd.Pe:
			return closeNarrow, 0
		}
		return neither, 0
	}
	if e.p.Writing != Horizontal && it.stance == lying && e.l.styles[it.style].Orientation == Mixed {
		return neither, 0 // the font has no form of it for vertical text
	}
	var h half
	if it.font != nil {
		h = e.half(it, r)
	}
	by := float64(h.by) * it.scale
	switch {
	case c == ucd.Ps:
		return opens, by
	case c == ucd.Pe:
		return closes, by
	case h.by == 0 && c == ucd.Pi:
		return openNarrow, 0
	case h.by == 0 && c == ucd.Pf:
		return closeNarrow, 0
	case h.by == 0:
		return neither, 0
	case 4*h.front < h.by:
		return closes, by
	case 4*h.front > 3*h.by:
		return opens, by
	}
	return centred, 0
}

// trim finds the marks of the paragraph that can lose their empty half: those that do
// next to another one, and those that end with it, which do at the end of a line.
func (e *Engine) trim() {
	e.trims, e.ends = e.trims[:0], e.ends[:0]
	if e.p.FullWidth || e.p.Cell > 0 || !e.marks {
		return
	}
	before, by := neither, 0.0
	at := int32(0)
	for i := range e.items {
		it := &e.items[i]
		st := &e.l.styles[it.style]
		// From right to left, the empty half can be on either side.
		own := it.stance == combined || it.tab || it.level&1 != 0 ||
			slices.ContainsFunc(st.Features, func(f shaping.Feature) bool { return f.Value != 0 && slices.Contains(spacing[:], f.Tag) })
		for k := it.start; k < it.end; {
			r, n := utf8.DecodeRuneInString(e.text[k:it.end])
			start := k
			if k += int32(n); e.l.breaks[start]&segment.Grapheme == 0 && start > int32(e.par[0]) {
				continue
			}
			s, w := neither, 0.0
			if !own && (r >= 0x2018 || r < 0x80) {
				s, w = e.sideOf(it, r)
			}
			lost := before == closes && by > 0 && (s == closes || s == closeNarrow || s == centred)
			if lost {
				e.trims = append(e.trims, trim{at, closes, by})
				if n := len(e.ends); n > 0 && e.ends[n-1].start == at {
					e.ends = e.ends[:n-1]
				}
			}
			if s == opens && w > 0 && before != neither && before != closeNarrow {
				e.trims = append(e.trims, trim{start, opens, w})
			}
			if s == closes && w > 0 && ucd.Lookup(r).Category != ucd.Po { // Chromium leaves full stops
				e.ends = append(e.ends, trim{start, closes, w})
			}
			before, by, at = s, w, start
		}
	}
}

func find(ts []trim, start int32) *trim {
	if len(ts) == 0 {
		return nil
	}
	i, ok := slices.BinarySearchFunc(ts, start, func(t trim, at int32) int { return int(t.start - at) })
	if !ok {
		return nil
	}
	return &ts[i]
}

// begin gives the first character of a line its empty half back.
func (e *Engine) begin() {
	if len(e.buf) == 0 || e.buf[0].flags&isTrimmed == 0 {
		return
	}
	c := &e.buf[0]
	if t := find(e.trims, c.start); t != nil && t.side == opens {
		c.adv += t.by
		c.flags &^= isTrimmed
	}
}

// room returns how much narrower a cluster can be at the end of a line.
func (e *Engine) room(c *cluster) float64 {
	if c.flags&(isTrimmed|isExtra) == 0 {
		if t := find(e.ends, c.start); t != nil {
			return t.by
		}
	}
	return 0
}

// front returns how much a trimmed cluster has lost in front.
func (e *Engine) front(c *cluster) float64 {
	if t := find(e.trims, c.start); t != nil && t.side == opens {
		return t.by
	}
	return 0
}
