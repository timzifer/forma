package shaping

import (
	"math/bits"
	"slices"
	"sort"

	"github.com/timzifer/forma/internal/be"
)

// How a feature is applied.
const (
	everywhere  = 1 << iota // to all of the text, so it needs no bit in the masks
	hasFallback             // we do it if the font does not
	manualZWNJ              // the lookups see these joiners
	manualZWJ
	globalSearch // take it from any language
	isRandom
	perSyllable
	manualJoiners = manualZWNJ | manualZWJ
)

const maxValue = 255 // of a feature

type featureInfo struct {
	tag   uint32
	max   uint32
	flags uint8
	value uint32 // where the user does not say
	stage [2]int
}

type pause func(s *Shaper)

// A builder collects the features of a plan. Pauses split them into stages.
type builder struct {
	p        *plan
	f        *layoutFont
	features []featureInfo
	stage    [2]int
	pauses   []pause // after stages of GSUB
	lang     [2]be.Data
}

func (b *builder) add(name string, flags uint8, value uint32) { b.addTag(tag(name), flags, value) }

func (b *builder) addTag(t uint32, flags uint8, value uint32) {
	f := featureInfo{tag: t, max: value, flags: flags, stage: b.stage}
	if flags&everywhere != 0 {
		f.value = value
	}
	b.features = append(b.features, f)
}

func (b *builder) enable(name string, flags uint8) { b.add(name, everywhere|flags, 1) }

func (b *builder) pause(f pause) {
	b.pauses = append(b.pauses, f)
	b.stage[0]++
}

func (b *builder) has(name string) bool {
	return b.f.gsub.feature(b.lang[0], tag(name)) != none || b.f.gpos.feature(b.lang[1], tag(name)) != none
}

type planFeature struct {
	tag      uint32
	index    [2]int
	stage    [2]int
	shift    uint8
	mask     uint32
	one      uint32 // mask for the value 1
	flags    uint8
	fallback bool // the font does not have it
}

type planLookup struct {
	l     *lookup
	index int
	mask  uint32
	zwnj  bool
	zwj   bool
	rand  bool
	syl   bool
}

type stage struct {
	end   int // of its lookups
	pause pause
}

// A plan is what is to be done to text in a font, script, language, direction
// and with some features.
type plan struct {
	key      planKey
	features []planFeature
	lookups  [2][]planLookup
	stages   [2][]stage
	pages    [2]pages
	global   uint32
	script   [2]uint32
	found    [2]bool
	model    *model

	frac, numr, dnom, rtlm, kernMask uint32

	hasFrac, hasVert, hasMark            bool
	zeroMarks, fallbackClasses           bool
	fallbackMarks, adjustMarks           bool
	gpos, kern, fallbackKern, morx, kerx bool
	arabic                               *arabicPlan
	indic                                *indicPlan
	khmer                                *khmerPlan
	masks                                [4]uint32 // of the shaper of the script
}

type planKey struct {
	script    uint32
	language  string
	direction Direction
	features  []Feature
}

func (k *planKey) equal(o *planKey) bool {
	if k.script != o.script || k.direction != o.direction || k.language != o.language || len(k.features) != len(o.features) {
		return false
	}
	for i, f := range k.features {
		g := o.features[i]
		if f.Tag != g.Tag || f.Value != g.Value || f.whole() != g.whole() {
			return false
		}
	}
	return true
}

func (f *layoutFont) plan(k *planKey) *plan {
	for _, p := range *f.plans.Load() {
		if p.key.equal(k) {
			return p
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	old := *f.plans.Load()
	for _, p := range old {
		if p.key.equal(k) {
			return p
		}
	}
	p := f.newPlan(k)
	if len(old) >= maxPlans {
		old = old[len(old)/2:]
	}
	plans := append(slices.Clone(old), p)
	f.plans.Store(&plans)
	return p
}

func (f *layoutFont) newPlan(k *planKey) *plan {
	p := &plan{key: *k}
	p.key.features = slices.Clone(k.features)
	b := &builder{p: p, f: f}
	scripts, languages := scriptTags(k.script, k.language), languageTags(k.language)
	for i, t := range [2]*table{&f.gsub, &f.gpos} {
		var s be.Data
		s, p.script[i], p.found[i] = t.script(scripts)
		b.lang[i] = language(s, languages)
	}
	horizontal := k.direction < TTB
	p.morx = f.aat.morx && (horizontal || len(f.gsub.lookups) == 0)
	p.model = modelFor(k.script, horizontal, p.script[0])
	if p.morx && p.model != &defaultModel {
		p.model = &dumbModel
	}
	b.collect(k)
	b.compile()

	p.frac, p.numr, p.dnom, p.rtlm = p.one("frac"), p.one("numr"), p.one("dnom"), p.one("rtlm")
	p.hasFrac = p.frac != 0 || p.numr != 0 && p.dnom != 0
	p.hasVert, p.hasMark = p.one("vert") != 0, p.one("mark") != 0
	kern := "kern"
	if !horizontal {
		kern = "vkrn"
	}
	hasKern := false
	if i := p.feature(tag(kern)); i != nil {
		p.kernMask, hasKern = i.mask, i.index[1] != none
	}
	p.fallbackClasses = f.classes == nil
	gpos := len(f.gpos.lookups) > 0 && (p.model.gpos == 0 || p.model.gpos == p.script[1])
	gsub := !p.morx && len(f.gsub.lookups) > 0
	if f.aat.kerx && !(gsub && gpos) {
		p.kerx = true
	} else {
		p.gpos = gpos
	}
	if !p.kerx && !(hasKern && p.gpos) {
		if f.aat.kerx {
			p.kerx = true
		} else if f.kern.ok {
			p.kern = p.model.fallback
		}
	}
	p.zeroMarks = p.model.zero != zeroNone && !p.kerx && !(p.kern && f.kern.machine)
	p.adjustMarks = !p.gpos && !p.kerx && !(p.kern && f.kern.cross)
	p.fallbackMarks = p.adjustMarks && p.model.fallback
	if p.morx {
		p.adjustMarks = false
	}
	if p.model.create != nil {
		p.model.create(f, p)
	}
	return p
}

var commonFeatures = [...]string{"abvm", "blwm", "ccmp", "locl", "rlig"}

var horizontalFeatures = [...]string{"calt", "clig", "curs", "dist", "liga", "rclt"}

func (b *builder) collect(k *planKey) {
	b.enable("rvrn", 0)
	b.pause(nil)
	switch k.direction {
	case LTR:
		b.enable("ltra", 0)
		b.enable("ltrm", 0)
	case RTL:
		b.enable("rtla", 0)
		b.add("rtlm", 0, 1)
	}
	b.add("frac", 0, 1)
	b.add("numr", 0, 1)
	b.add("dnom", 0, 1)
	b.add("rand", everywhere|isRandom, maxValue)
	m := b.p.model
	if m.collect != nil {
		m.collect(b)
	}
	for _, f := range commonFeatures {
		b.enable(f, 0)
	}
	b.enable("mark", manualJoiners)
	b.enable("mkmk", manualJoiners)
	if k.direction < TTB {
		for _, f := range horizontalFeatures {
			b.enable(f, 0)
		}
		b.enable("kern", hasFallback)
	} else {
		// Fonts have it, but not always for the script.
		b.enable("vert", globalSearch)
	}
	for _, f := range k.features {
		flags := uint8(0)
		if f.whole() {
			flags = everywhere
		}
		b.addTag(uint32(f.Tag), flags, min(f.Value, 1<<30))
	}
	if m.override != nil {
		m.override(b)
	}
}

// compile merges what was said about each feature, gives those that need it
// bits in the masks, and lists the lookups of each stage.
func (b *builder) compile() {
	p := b.p
	p.global = globalBit
	tables := [2]*table{&b.f.gsub, &b.f.gpos}
	fs := b.features
	sort.SliceStable(fs, func(i, j int) bool { return fs[i].tag < fs[j].tag })
	j := 0
	for i := 1; i < len(fs); i++ {
		f, o := &fs[i], &fs[j]
		if f.tag != o.tag {
			j++
			fs[j] = *f
			continue
		}
		if f.flags&everywhere != 0 {
			o.flags |= everywhere
			o.max, o.value = f.max, f.value
		} else {
			o.flags &^= everywhere
			o.max = max(o.max, f.max)
		}
		o.flags |= f.flags & hasFallback
		o.stage[0], o.stage[1] = min(o.stage[0], f.stage[0]), min(o.stage[1], f.stage[1])
	}
	fs = fs[:j+1]

	var required, requiredStage [2]int
	var requiredTag [2]uint32
	for i, t := range tables {
		required[i], requiredTag[i] = t.required(b.lang[i])
	}
	next := 1
	for i := range fs {
		f := &fs[i]
		n := 0
		one := f.flags&everywhere != 0 && f.max == 1
		if !one {
			n = min(8, bits.Len32(f.max))
		}
		if f.max == 0 || next+n >= 31 {
			continue
		}
		pf := planFeature{tag: f.tag, stage: f.stage, flags: f.flags}
		found := false
		for i, t := range tables {
			if required[i] != none && requiredTag[i] == f.tag {
				requiredStage[i] = f.stage[i]
			}
			pf.index[i] = t.feature(b.lang[i], f.tag)
			found = found || pf.index[i] != none
		}
		if !found && f.flags&globalSearch != 0 {
			for i, t := range tables {
				pf.index[i] = find(t.d.At16(6), 0, f.tag)
				found = found || pf.index[i] != none
			}
		}
		if !found && f.flags&hasFallback == 0 {
			continue
		}
		pf.fallback = !found
		if one {
			pf.shift, pf.mask = 31, globalBit
		} else {
			pf.shift, pf.mask = uint8(next), 1<<(next+n)-1<<next
			next += n
			p.global |= f.value << pf.shift & pf.mask
		}
		pf.one = 1 << pf.shift & pf.mask
		p.features = append(p.features, pf)
	}
	b.pause(nil)
	b.stage[1]++

	for i, t := range tables {
		p.pages[i] = newPages(b.f.font.NumGlyphs())
		last := 0
		add := func(feature int, pl planLookup) {
			if feature == none {
				return
			}
			t.featureLookups(feature, func(n int) {
				pl.index = n
				p.lookups[i] = append(p.lookups[i], pl)
			})
		}
		for st := range b.stage[i] {
			if requiredStage[i] == st {
				add(required[i], planLookup{mask: globalBit, zwnj: true, zwj: true})
			}
			for _, f := range p.features {
				if f.stage[i] == st {
					add(f.index[i], planLookup{mask: f.mask, zwnj: f.flags&manualZWNJ == 0, zwj: f.flags&manualZWJ == 0,
						rand: f.flags&isRandom != 0, syl: f.flags&perSyllable != 0})
				}
			}
			ls := p.lookups[i][last:]
			sort.SliceStable(ls, func(a, b int) bool { return ls[a].index < ls[b].index })
			n := 0
			for _, l := range ls {
				if n > 0 && ls[n-1].index == l.index {
					o := &ls[n-1]
					o.mask |= l.mask
					o.zwnj, o.zwj = o.zwnj && l.zwnj, o.zwj && l.zwj
					continue
				}
				ls[n] = l
				n++
			}
			last += n
			p.lookups[i] = p.lookups[i][:last]
			var f pause
			if i == 0 {
				f = b.pauses[st]
			}
			p.stages[i] = append(p.stages[i], stage{last, f})
		}
		for k := range p.lookups[i] {
			l := &p.lookups[i][k]
			l.l = t.lookup(l.index)
			p.pages[i].add(l.l, 1<<(k&63))
		}
	}
}

func (p *plan) feature(t uint32) *planFeature {
	for i := range p.features {
		if p.features[i].tag == t {
			return &p.features[i]
		}
	}
	return nil
}

func (p *plan) one(name string) uint32 {
	if f := p.feature(tag(name)); f != nil {
		return f.one
	}
	return 0
}

// stageLookups returns the lookups of the stage a feature of GSUB is in.
func (p *plan) stageLookups(name string) []planLookup {
	f := p.feature(tag(name))
	if f == nil {
		return nil
	}
	start, st := 0, f.stage[0]
	if st > 0 {
		start = p.stages[0][st-1].end
	}
	return p.lookups[0][start:p.stages[0][st].end]
}

// apply runs the lookups of GSUB or GPOS.
func (s *Shaper) apply(which int) {
	p, c := s.p, &s.a
	t := &s.f.gsub
	if which == 1 {
		t = &s.f.gpos
	}
	c.start(&s.b, s.f, t, p.pages[which], s.b.dir)
	i := 0
	for _, st := range p.stages[which] {
		for ; i < st.end; i++ {
			l, bit := &p.lookups[which][i], uint64(1)<<(i&63)
			if c.run&bit == 0 || len(s.b.info) > s.b.max {
				continue
			}
			c.use(l.l.props, l.mask, l.zwnj, l.zwj, l.syl, l.rand)
			c.string(l.l, bit)
		}
		if st.pause != nil {
			st.pause(s)
		}
	}
}
