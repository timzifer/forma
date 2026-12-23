// Package testfonts holds small fonts for tests. Their license is data/OFL.txt.
package testfonts

import _ "embed"

var (
	//go:embed data/NotoSans.ttf
	Sans []byte // Latin
	//go:embed data/NotoNaskhArabic.ttf
	Arabic []byte
	//go:embed data/NotoSansDevanagari.ttf
	Devanagari []byte
	//go:embed data/SourceSerifVariable.ttf
	Variable []byte // the letters abc, with gvar, HVAR and VVAR
	//go:embed data/AdobeVFPrototype.otf
	CFF2 []byte // the dollar, with two shapes
)

// All lists the fonts.
var All = [][]byte{Sans, Arabic, Devanagari, Variable, CFF2}
