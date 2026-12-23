package shaping

var useModel = model{
	collect: func(b *builder) {
		b.pause((*Shaper).syllablesUSE)
		b.enable("locl", perSyllable)
		b.enable("ccmp", perSyllable)
		b.enable("nukt", perSyllable)
		b.enable("akhn", manualZWJ|perSyllable)
		b.pause((*Shaper).forgetSubstituted)
		b.add("rphf", manualZWJ|perSyllable, 1)
		b.pause((*Shaper).recordRepha)
		b.enable("pref", manualZWJ|perSyllable)
		b.pause((*Shaper).recordPref)
		for _, f := range [...]string{"rkrf", "abvf", "blwf", "half", "pstf", "vatu", "cjct"} {
			b.enable(f, manualZWJ|perSyllable)
		}
		b.pause((*Shaper).reorderUSE)
		b.pause(nil)
		for _, f := range topographical {
			b.add(f, 0, 1)
		}
		b.pause(nil)
		for _, f := range [...]string{"abvs", "blws", "haln", "pres", "psts"} {
			b.enable(f, manualZWJ)
		}
	},
	create: func(f *layoutFont, p *plan) {
		p.masks[useRphf] = p.one("rphf")
		if joins(p.key.script) {
			p.arabic = newArabicPlan(f, p)
			return
		}
		for i, name := range topographical {
			if m := p.one(name); m != globalBit {
				p.masks[i] = m
			}
		}
	},
	preprocess: (*Shaper).constrainVowels,
	compose:    composeBase,
	masks: func(s *Shaper) {
		if s.p.arabic != nil {
			s.join()
		}
		in := s.b.info
		for i := range in {
			in[i].cat, in[i].aux = categoriesOf(in[i].r).use, 0
		}
	},
	norm: normFull,
	zero: zeroEarly,
}

var topographical = [...]string{"isol", "init", "medi", "fina"}

// Places in plan.masks.
const (
	useIsol = iota
	useInit
	useMedi
	useFina
	useRphf
)

// joins reports whether the letters of a script join as those of Arabic do.
func joins(script uint32) bool {
	switch unpack(script) {
	case "Adlm", "Arab", "Chrs", "Rohg", "Mand", "Mani", "Mong", "Nkoo", "Ougr", "Phag", "Phlp", "Sogd", "Syrc":
		return true
	}
	return false
}

func (s *Shaper) syllablesUSE() {
	b := &s.b
	in := b.info
	// Characters that are not seen do not count, and neither does a non-joiner
	// before a mark.
	mark := false
	for i := len(in) - 1; i >= 0; i-- {
		switch g := &in[i]; {
		case g.cat == useCGJ:
			g.cat |= skipped
		case g.cat == useZWNJ && mark:
			g.cat |= skipped
			mark = false
		default:
			mark = g.uniMark()
		}
	}
	s.findSyllables(&useMachine, useBrokenCluster)
	for i := range in {
		in[i].cat &^= skipped
	}
	if m := s.p.masks[useRphf]; m != 0 {
		for i := 0; i < len(in); {
			j := b.syllableEnd(i)
			n := 1
			if in[i].cat != useR {
				n = min(3, j-i)
			}
			for k := i; k < i+n; k++ {
				in[k].mask |= m
			}
			i = j
		}
	}
	if s.p.arabic == nil {
		s.joinSyllables()
	}
}

// joinSyllables gives syllables the forms that depend on their neighbours.
func (s *Shaper) joinSyllables() {
	b, m := &s.b, s.p.masks[:useRphf]
	all := m[useIsol] | m[useInit] | m[useMedi] | m[useFina]
	if all == 0 {
		return
	}
	in := b.info
	set := func(start, end, form int) {
		for i := start; i < end; i++ {
			in[i].mask = in[i].mask&^all | m[form]
		}
	}
	const no = -1
	last, start := no, 0
	for i := 0; i < len(in); {
		j := b.syllableEnd(i)
		switch in[i].syllable & 15 {
		case useHieroglyphCluster, useNonCluster:
			last = no
		default:
			form := useIsol
			if last != no {
				form = useFina
				if last == useFina {
					set(start, i, useMedi)
				} else {
					set(start, i, useInit)
				}
			}
			set(i, j, form)
			last = form
		}
		start, i = i, j
	}
}

func (s *Shaper) forgetSubstituted() {
	for i := range s.b.info {
		s.b.info[i].props &^= propSubstituted
	}
}

func (s *Shaper) recordRepha() {
	if m := s.p.masks[useRphf]; m != 0 {
		in := s.b.info
		for i := 0; i < len(in); {
			j := s.b.syllableEnd(i)
			for ; i < j && in[i].mask&m != 0; i++ {
				if in[i].substituted() {
					in[i].cat = useR
					break
				}
			}
			i = j
		}
	}
	s.forgetSubstituted()
}

func (s *Shaper) recordPref() {
	in := s.b.info
	for i := 0; i < len(in); {
		j := s.b.syllableEnd(i)
		for ; i < j; i++ {
			if in[i].substituted() {
				in[i].cat = useVPre
				break
			}
		}
		i = j
	}
}

const (
	useHalants  = 1<<useH | 1<<useHVM | 1<<useIS
	usePostBase = 1<<useFAbv | 1<<useFBlw | 1<<useFPst | 1<<useFMAbv | 1<<useFMBlw | 1<<useFMPst |
		1<<useMAbv | 1<<useMBlw | 1<<useMPst | 1<<useMPre | 1<<useVAbv | 1<<useVBlw | 1<<useVPst | 1<<useVPre |
		1<<useVMAbv | 1<<useVMBlw | 1<<useVMPst | 1<<useVMPre
	useReordered = 1<<useViramaTerminatedCluster | 1<<useSakotTerminatedCluster | 1<<useStandardCluster |
		1<<useSymbolCluster | 1<<useBrokenCluster
)

func (s *Shaper) reorderUSE() {
	s.dottedCircles(useBrokenCluster, useB, useR, 0)
	b := &s.b
	in := b.info
	for start := 0; start < len(in); {
		end := b.syllableEnd(start)
		if 1<<(in[start].syllable&15)&useReordered != 0 {
			if in[start].cat == useR && end-start > 1 {
				// The repha goes to the end, but before what follows the base.
				for i := start + 1; i < end; i++ {
					post := 1<<in[i].cat&uint64(usePostBase) != 0 || in[i].is(useHalants)
					if !post && i < end-1 {
						continue
					}
					if post {
						i--
					}
					b.merge(start, i+1)
					move(in, start, i)
					break
				}
			}
			to := start
			for i := start; i < end; i++ {
				if in[i].is(useHalants) {
					to = i + 1
				} else if (in[i].cat == useVPre || in[i].cat == useVMPre) && in[i].ligComp() == 0 && to < i {
					b.merge(to, i+1)
					move(in, i, to)
				}
			}
		}
		start = end
	}
}
