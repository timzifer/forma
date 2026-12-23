package segment

import "github.com/timzifer/forma/internal/ucd"

// Sets of line breaking classes, as bits.
type classes uint64

func set(c ...ucd.Line) (s classes) {
	for _, c := range c {
		s |= 1 << c
	}
	return s
}

func (s classes) has(c ucd.Line) bool { return s>>c&1 != 0 }

var (
	hard     = set(ucd.LBBK, ucd.LBCR, ucd.LBLF, ucd.LBNL)
	letters  = set(ucd.LBAL, ucd.LBHL)
	quotes   = set(ucd.LBQU, ucd.LBQUPi, ucd.LBQUPf)
	hyphens  = set(ucd.LBHY, ucd.LBHH)
	hangul   = set(ucd.LBJL, ucd.LBJV, ucd.LBJT, ucd.LBH2, ucd.LBH3)
	pictures = set(ucd.LBID, ucd.LBEB, ucd.LBEM)
	signs    = set(ucd.LBPR, ucd.LBPO)

	noMarks    = hard | set(ucd.LBSP, ucd.LBZW)
	notAfter   = set(ucd.LBWJ, ucd.LBGL)                                                                                       // LB11, LB12
	notBefore  = set(ucd.LBWJ, ucd.LBCL, ucd.LBCP, ucd.LBEX, ucd.LBSY)                                                         // LB11, LB13
	opensQuote = hard | quotes | set(ucd.LBOP, ucd.LBGL, ucd.LBSP, ucd.LBZW)                                                   // LB15a
	endsQuote  = hard | quotes | set(ucd.LBSP, ucd.LBGL, ucd.LBWJ, ucd.LBCL, ucd.LBCP, ucd.LBEX, ucd.LBIS, ucd.LBSY, ucd.LBZW) // LB15b
	startsWord = hard | set(ucd.LBSP, ucd.LBZW, ucd.LBCB, ucd.LBGL)                                                            // LB20a
	clings     = set(ucd.LBBA, ucd.LBHH, ucd.LBHY, ucd.LBNS, ucd.LBIN)                                                         // LB21, LB22
)

func (g *Segmenter) lines(dst []Break, s string) {
	// LB9 and LB10: marks belong to the character before them.
	u := g.units[:0]
	for i, r := range s {
		p := ucd.Lookup(r)
		c := p.Line
		if c == ucd.LBCM || c == ucd.LBZWJ {
			zwj := c == ucd.LBZWJ
			if len(u) > 0 && !noMarks.has(ucd.Line(u[len(u)-1].class)) {
				if l := &u[len(u)-1]; zwj {
					l.flags |= joins
				} else {
					l.flags &^= joins
				}
				continue
			}
			x := unit{at: int32(i), class: uint8(ucd.LBAL)}
			if zwj {
				x.flags = joins
			}
			u = append(u, x)
			continue
		}
		x := unit{at: int32(i), class: uint8(c)}
		if p.Flags&(ucd.EastAsian|ucd.Pictographic) != 0 {
			if p.Flags&ucd.EastAsian != 0 {
				x.flags |= eastAsian
			}
			if p.Flags&ucd.Pictographic != 0 && p.Category == ucd.Cn {
				x.flags |= unassigned
			}
		}
		if r == 0x25CC {
			x.flags |= dotted
		}
		u = append(u, x)
	}
	g.units = u

	dst[len(s)] |= Line
	if len(u) == 0 {
		return
	}
	var (
		base    = 0   // the last unit that is not a space
		number  uint8 // 1 in NU (SY|IS)*, 2 after CL or CP behind it
		regions = 0   // regional indicators in a row
		last    = len(u) - 1
	)
	for i := 1; i <= last; i++ {
		ua, ub := u[i-1], u[i]
		a, b := ucd.Line(ua.class), ucd.Line(ub.class)

		// What the units up to a are.
		if a != ucd.LBSP {
			base = i - 1
		}
		switch {
		case a == ucd.LBNU:
			number = 1
		case number == 1 && (a == ucd.LBSY || a == ucd.LBIS):
		case number == 1 && (a == ucd.LBCL || a == ucd.LBCP):
			number = 2
		default:
			number = 0
		}
		if a == ucd.LBRI {
			regions++
		} else {
			regions = 0
		}

		if a == ucd.LBAL && (b == ucd.LBAL || b == ucd.LBSP) && (ua.flags|ub.flags)&(dotted|joins) == 0 {
			continue // the most common pairs
		}
		p := ucd.Line(u[base].class)
		if p == ucd.LBSP { // the text begins with spaces
			p = ucd.LBCB
		}
		next := func(k int) ucd.Line {
			if i+k > last {
				return ucd.LBSP
			}
			return ucd.Line(u[i+k].class)
		}

		switch {
		case hard.has(a):
			if a != ucd.LBCR || b != ucd.LBLF {
				dst[ub.at] |= Line | Must
			}
			continue
		case hard.has(b), b == ucd.LBSP, b == ucd.LBZW: // LB6, LB7
			continue
		case p == ucd.LBZW: // LB8
			dst[ub.at] |= Line
			continue
		case ua.flags&joins != 0: // LB8a
			continue
		case notAfter.has(a), notBefore.has(b): // LB11, LB12, LB13
			continue
		case b == ucd.LBGL && a != ucd.LBSP && a != ucd.LBBA && !hyphens.has(a): // LB12a
			continue
		case p == ucd.LBOP: // LB14
			continue
		case p == ucd.LBQUPi && (base == 0 || opensQuote.has(ucd.Line(u[base-1].class))): // LB15a
			continue
		case b == ucd.LBQUPf && (i == last || endsQuote.has(next(1))): // LB15b
			continue
		case b == ucd.LBIS:
			if a == ucd.LBSP && next(1) == ucd.LBNU { // LB15c
				dst[ub.at] |= Line
			}
			continue // LB15d
		case b == ucd.LBNS && (p == ucd.LBCL || p == ucd.LBCP): // LB16
			continue
		case b == ucd.LBB2 && p == ucd.LBB2: // LB17
			continue
		case a == ucd.LBSP: // LB18
			dst[ub.at] |= Line
			continue
		case b == ucd.LBQU || b == ucd.LBQUPf || a == ucd.LBQU || a == ucd.LBQUPi: // LB19
			continue
		case b == ucd.LBQUPi && (ua.flags&eastAsian == 0 || i == last || u[i+1].flags&eastAsian == 0): // LB19a
			continue
		case a == ucd.LBQUPf && (ub.flags&eastAsian == 0 || i < 2 || u[i-2].flags&eastAsian == 0):
			continue
		case a == ucd.LBCB || b == ucd.LBCB: // LB20
			dst[ub.at] |= Line
			continue
		case hyphens.has(a) && letters.has(b) && (i < 2 || startsWord.has(ucd.Line(u[i-2].class))): // LB20a
			continue
		case clings.has(b) || a == ucd.LBBB: // LB21, LB22
			continue
		case hyphens.has(a) && b != ucd.LBHL && i >= 2 && ucd.Line(u[i-2].class) == ucd.LBHL: // LB21a
			continue
		case a == ucd.LBSY && b == ucd.LBHL: // LB21b
			continue
		case letters.has(a) && b == ucd.LBNU || a == ucd.LBNU && letters.has(b): // LB23
			continue
		case a == ucd.LBPR && pictures.has(b) || pictures.has(a) && b == ucd.LBPO: // LB23a
			continue
		case signs.has(a) && letters.has(b) || letters.has(a) && signs.has(b): // LB24
			continue
		case number != 0 && signs.has(b), number == 1 && b == ucd.LBNU: // LB25
			continue
		case signs.has(a) && (b == ucd.LBNU || b == ucd.LBOP && (next(1) == ucd.LBNU || next(1) == ucd.LBIS && next(2) == ucd.LBNU)):
			continue
		case (a == ucd.LBHY || a == ucd.LBIS) && b == ucd.LBNU:
			continue
		case a == ucd.LBJL && (b == ucd.LBJL || b == ucd.LBJV || b == ucd.LBH2 || b == ucd.LBH3): // LB26
			continue
		case (a == ucd.LBJV || a == ucd.LBH2) && (b == ucd.LBJV || b == ucd.LBJT):
			continue
		case (a == ucd.LBJT || a == ucd.LBH3) && b == ucd.LBJT:
			continue
		case hangul.has(a) && b == ucd.LBPO || a == ucd.LBPR && hangul.has(b): // LB27
			continue
		case letters.has(a) && letters.has(b): // LB28
			continue
		case a == ucd.LBAP && aksara(ub): // LB28a
			continue
		case aksara(ua) && (b == ucd.LBVF || b == ucd.LBVI):
			continue
		case a == ucd.LBVI && i >= 2 && aksara(u[i-2]) && aksara(ub) && b != ucd.LBAS:
			continue
		case aksara(ua) && aksara(ub) && next(1) == ucd.LBVF:
			continue
		case a == ucd.LBIS && letters.has(b): // LB29
			continue
		case (letters.has(a) || a == ucd.LBNU) && b == ucd.LBOP && ub.flags&eastAsian == 0: // LB30
			continue
		case a == ucd.LBCP && ua.flags&eastAsian == 0 && (letters.has(b) || b == ucd.LBNU):
			continue
		case a == ucd.LBRI && b == ucd.LBRI && regions%2 == 1: // LB30a
			continue
		case b == ucd.LBEM && (a == ucd.LBEB || ua.flags&unassigned != 0): // LB30b
			continue
		}
		dst[ub.at] |= Line // LB31
	}
	if hard.has(ucd.Line(u[last].class)) {
		dst[len(s)] |= Must
	}
}

// aksara reports whether u is AK, AS or a dotted circle.
func aksara(u unit) bool {
	c := ucd.Line(u.class)
	return c == ucd.LBAK || c == ucd.LBAS || u.flags&dotted != 0
}
