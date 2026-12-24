package shaping

import (
	"sync/atomic"

	"github.com/timzifer/forma/font"
)

// Most fonts kern with a lookup of pairs that moves the second glyph and does
// nothing else. A text has few different pairs, and finding one in the tables
// takes a while, so each lookup of this kind remembers some.

const (
	pairCacheBits = 11
	pairCacheSize = 1 << pairCacheBits
)

// A pairCache has the last pair for each hash, for all goroutines: the glyphs
// in the high half, and below them the bits that follow and the value.
type pairCache [pairCacheSize]atomic.Uint64

const (
	pairKnown = 1 << 16
	pairFound = 1 << 17 // a subtable has the pair
)

// kerns reports whether the lookup has nothing but pairs with an advance for
// the first glyph.
func (l *lookup) kerns() bool {
	for i := range l.subs {
		if s := &l.subs[i]; s.kind != posPair || s.v1 != 4 || s.v2 != 0 {
			return false
		}
	}
	return len(l.subs) > 0
}

// kern does for a lookup with a pairCache what string does for all.
func (c *applier) kern(l *lookup, bit uint64) {
	b := c.b
	in := b.info
	for i := 0; i < len(in) && b.ops >= 0; {
		g := &in[i]
		if c.pages.of(g.gid)&bit == 0 || g.mask&c.mask == 0 || !c.fits(g, c.props) {
			i++
			continue
		}
		j := c.next(i, 0, nil)
		if j < 0 {
			i++
			continue
		}
		v := l.pair(g.gid, in[j].gid)
		if v&pairFound == 0 {
			i++
			continue
		}
		if d := int32(int16(v)); d != 0 {
			b.pos[i].xAdv += d
			b.unsafe(i, j+1)
		}
		i = j
	}
	b.idx = 0
}

// pair returns what the lookup has for two glyphs, as in a pairCache.
func (l *lookup) pair(g, h font.GID) uint64 {
	key := uint32(g)<<16 | uint32(h)
	at := &l.pairs[key*0x9E3779B1>>(32-pairCacheBits)]
	v := at.Load()
	if uint32(v>>32) == key && v&pairKnown != 0 {
		return v
	}
	v = uint64(key)<<32 | pairKnown
	for i := range l.subs {
		s := &l.subs[i]
		if !s.starts.maybe(g) {
			continue
		}
		if n := s.cov.index(g); n >= 0 {
			if d, at, ok := s.pair(n, g, h); ok {
				v |= pairFound | uint64(uint16(d.I16(at)))
				break
			}
		}
	}
	at.Store(v)
	return v
}
