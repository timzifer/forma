// Package testfonts holds small fonts for tests. Their license is data/OFL.txt,
// but for test.cff, which is part of this project.
package testfonts

import (
	_ "embed"
	"encoding/binary"
	"maps"
	"slices"
)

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
	//go:embed data/test.cff
	CFF []byte // a program without tables, made for the tests: A, acute, Aacute of both, and box
)

// All lists the fonts.
var All = [][]byte{Sans, Arabic, Devanagari, Variable, CFF2}

// WithTables returns a font with other or additional tables.
func WithTables(data []byte, tables map[string][]byte) []byte {
	be := binary.BigEndian
	all := map[string][]byte{}
	for i := range int(be.Uint16(data[4:])) {
		r := data[12+16*i:]
		all[string(r[:4])] = data[be.Uint32(r[8:]):][:be.Uint32(r[12:])]
	}
	maps.Copy(all, tables)
	names := slices.Sorted(maps.Keys(all))
	out := append([]byte{}, data[:4]...)
	out = be.AppendUint16(out, uint16(len(names)))
	out = append(out, 0, 0, 0, 0, 0, 0)
	at := 12 + 16*len(names)
	for _, n := range names {
		out = append(out, n...)
		out = be.AppendUint32(out, 0)
		out = be.AppendUint32(out, uint32(at))
		out = be.AppendUint32(out, uint32(len(all[n])))
		at += (len(all[n]) + 3) &^ 3
	}
	for _, n := range names {
		out = append(out, all[n]...)
		for len(out)%4 != 0 {
			out = append(out, 0)
		}
	}
	return out
}
