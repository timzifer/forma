package shaping

import "github.com/timzifer/forma/internal/ucd"

var khmerModel = model{
	collect: func(b *builder) {
		b.pause(func(s *Shaper) { s.findSyllables(&khmerMachine, khmerBrokenCluster) })
		b.pause((*Shaper).reorderKhmer)
		b.enable("locl", perSyllable)
		b.enable("ccmp", perSyllable)
		for _, f := range khmerFeatures {
			b.add(f, manualJoiners|perSyllable, 1)
		}
		b.pause(nil)
		for _, f := range [...]string{"pres", "abvs", "blws", "psts"} {
			b.enable(f, manualJoiners)
		}
	},
	override: func(b *builder) {
		b.enable("clig", 0)
		b.add("liga", everywhere, 0)
	},
	create: func(_ *layoutFont, p *plan) {
		for i, f := range khmerFeatures {
			p.masks[i] = p.one(f)
		}
	},
	decompose: func(r rune) (rune, rune, bool) {
		switch r {
		case 0x17BE, 0x17BF, 0x17C0, 0x17C4, 0x17C5:
			return 0x17C1, r, true
		}
		return ucd.Decompose(r)
	},
	compose: composeBase,
	masks:   (*Shaper).indicCategories,
	norm:    normFull,
	zero:    zeroNone,
}

var khmerFeatures = [...]string{"pref", "blwf", "abvf", "pstf", "cfar"}

func (s *Shaper) reorderKhmer() {
	b := &s.b
	s.dottedCircles(khmerBrokenCluster, khmerDOTTEDCIRCLE, -1, 0)
	for i := 0; i < len(b.info); {
		j := b.syllableEnd(i)
		if b.info[i].syllable&15 != khmerNonKhmerCluster {
			s.reorderKhmerSyllable(i, j)
		}
		i = j
	}
}

func (s *Shaper) reorderKhmerSyllable(start, end int) {
	b, in, m := &s.b, s.b.info, &s.p.masks
	for i := start + 1; i < end; i++ {
		in[i].mask |= m[1] | m[2] | m[3]
	}
	coengs := 0
	for i := start + 1; i < end; i++ {
		switch {
		case in[i].cat == khmerH && coengs <= 2 && i+1 < end:
			// The sign Coeng makes the letter after it a small one. With Ro it goes
			// to the front.
			coengs++
			if in[i+1].cat != khmerRa {
				continue
			}
			in[i].mask |= m[0]
			in[i+1].mask |= m[0]
			b.merge(start, i+2)
			move(in, i, start)
			move(in, i+1, start+1)
			for j := i + 2; j < end; j++ {
				in[j].mask |= m[4]
			}
			coengs = 2
		case in[i].cat == khmerVPre:
			b.merge(start, i+1)
			move(in, i, start)
		}
	}
}
