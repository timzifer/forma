package shaping

var myanmarModel = model{
	collect: func(b *builder) {
		b.pause(func(s *Shaper) { s.findSyllables(&myanmarMachine, myanmarBrokenCluster) })
		b.enable("locl", 0)
		b.enable("ccmp", 0)
		b.pause((*Shaper).reorderMyanmar)
		for _, f := range [...]string{"rphf", "pref", "blwf", "pstf"} {
			b.enable(f, manualZWJ|perSyllable)
			b.pause(nil)
		}
		b.pause(nil)
		for _, f := range [...]string{"pres", "abvs", "blws", "psts"} {
			b.enable(f, manualZWJ)
		}
	},
	masks: (*Shaper).indicCategories,
	norm:  normFull,
	zero:  zeroEarly,
}

const myanmarConsonants = 1<<myanmarC | 1<<myanmarCS | 1<<myanmarRa | 1<<myanmarIV | 1<<myanmarGB | 1<<myanmarDOTTEDCIRCLE

func (s *Shaper) reorderMyanmar() {
	b := &s.b
	s.dottedCircles(myanmarBrokenCluster, myanmarDOTTEDCIRCLE, -1, 0)
	for i := 0; i < len(b.info); {
		j := b.syllableEnd(i)
		if b.info[i].syllable&15 != myanmarNonMyanmarCluster {
			s.reorderMyanmarSyllable(i, j)
		}
		i = j
	}
}

func (s *Shaper) reorderMyanmarSyllable(start, end int) {
	b, in := &s.b, s.b.info
	limit := start
	if start+3 <= end && in[start].cat == myanmarRa && in[start+1].cat == myanmarAs && in[start+2].cat == myanmarH {
		// Kinzi is written above the letter after it.
		limit += 3
	}
	base := start
	for i := limit; i < end; i++ {
		if in[i].is(myanmarConsonants) {
			base = i
			break
		}
	}
	i := start
	for ; i < limit; i++ {
		in[i].aux = posAfterMain
	}
	for ; i < base; i++ {
		in[i].aux = posPreC
	}
	if i < end {
		in[i].aux = posBaseC
		i++
	}
	pos := uint8(posAfterMain)
	for ; i < end; i++ {
		g := &in[i]
		switch {
		case g.cat == myanmarMR:
			g.aux = posPreC
			continue
		case g.cat == myanmarVPre:
			g.aux = posPreM
			continue
		case g.cat == myanmarVS:
			g.aux = in[i-1].aux
			continue
		case pos == posAfterMain && g.cat == myanmarVBlw:
			pos = posBelowC
		case pos == posBelowC && g.cat == myanmarA:
			g.aux = posBeforeSub
			continue
		case pos == posBelowC && g.cat != myanmarVBlw:
			pos = posAfterSub
		}
		g.aux = pos
	}
	b.sort(start, end, func(g *info) uint8 { return g.aux })
	flipMatras(in[start:end], 1<<myanmarVPre)
}

// flipMatras puts the vowels before the base in reverse, but keeps what belongs
// to each after it.
func flipMatras(in []info, vowels uint64) {
	first, last := -1, -1
	for i := range in {
		if in[i].aux == posPreM {
			if first < 0 {
				first = i
			}
			last = i
		}
	}
	if first == last {
		return
	}
	reverse(in[first : last+1])
	for i, j := first, first; j <= last; j++ {
		if 1<<in[j].cat&vowels != 0 {
			reverse(in[i : j+1])
			i = j + 1
		}
	}
}
