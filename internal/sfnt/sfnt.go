// Package sfnt writes the files of TrueType and OpenType fonts.
package sfnt

import (
	"cmp"
	"encoding/binary"
	"slices"
)

// Table is a table of a font.
type Table struct {
	Tag  string // 4 bytes
	Data []byte
}

// Checksum sums up data as numbers of 32 bits.
func Checksum(data []byte) uint32 {
	var sum uint32
	for len(data) >= 4 {
		sum += binary.BigEndian.Uint32(data)
		data = data[4:]
	}
	var rest [4]byte
	copy(rest[:], data)
	return sum + binary.BigEndian.Uint32(rest[:])
}

// Build writes a font. It sorts the tables and leaves their data alone.
func Build(flavor uint32, tables []Table) []byte {
	slices.SortStableFunc(tables, func(a, b Table) int { return cmp.Compare(a.Tag, b.Tag) })
	n := len(tables)
	size := 12 + 16*n
	for i := range tables {
		size += (len(tables[i].Data) + 3) &^ 3
	}
	out := make([]byte, 12+16*n, size)
	Header(out, flavor, n)
	head := -1
	for i, t := range tables {
		at := len(out)
		out = append(out, t.Data...)
		out = append(out, 0, 0, 0)[:(len(out)+3)&^3]
		if t.Tag == "head" && len(t.Data) >= 12 {
			head = at
			clear(out[at+8 : at+12]) // set below
		}
		e := out[12+16*i:]
		copy(e, t.Tag)
		binary.BigEndian.PutUint32(e[4:], Checksum(out[at:]))
		binary.BigEndian.PutUint32(e[8:], uint32(at))
		binary.BigEndian.PutUint32(e[12:], uint32(len(t.Data)))
	}
	if head >= 0 {
		binary.BigEndian.PutUint32(out[head+8:], 0xB1B0AFBA-Checksum(out))
	}
	return out
}

// Header writes the first 12 bytes of a font with n tables.
func Header(b []byte, flavor uint32, n int) {
	power := 0
	for 2<<power <= n {
		power++
	}
	binary.BigEndian.PutUint32(b, flavor)
	binary.BigEndian.PutUint16(b[4:], uint16(n))
	binary.BigEndian.PutUint16(b[6:], uint16(16<<power))
	binary.BigEndian.PutUint16(b[8:], uint16(power))
	binary.BigEndian.PutUint16(b[10:], uint16(16*n-16<<power))
}
