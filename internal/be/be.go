// Package be reads the big-endian tables of fonts. Reading outside of a table
// gives zero, so damaged fonts need no checks where they are read.
package be

// Data is a table or a part of one.
type Data []byte

// U8 returns the byte at i.
func (d Data) U8(i int) int {
	if uint(i) < uint(len(d)) {
		return int(d[i])
	}
	return 0
}

// U16 returns the 16-bit number at i.
func (d Data) U16(i int) int {
	if i < 0 || i+2 > len(d) {
		return 0
	}
	return int(d[i])<<8 | int(d[i+1])
}

// I16 returns the signed 16-bit number at i.
func (d Data) I16(i int) int { return int(int16(d.U16(i))) }

// U24 returns the 24-bit number at i.
func (d Data) U24(i int) int {
	if i < 0 || i+3 > len(d) {
		return 0
	}
	return int(d[i])<<16 | int(d[i+1])<<8 | int(d[i+2])
}

// U32 returns the 32-bit number at i.
func (d Data) U32(i int) uint32 {
	if i < 0 || i+4 > len(d) {
		return 0
	}
	return uint32(d[i])<<24 | uint32(d[i+1])<<16 | uint32(d[i+2])<<8 | uint32(d[i+3])
}

// I32 returns the signed 32-bit number at i.
func (d Data) I32(i int) int { return int(int32(d.U32(i))) }

// From returns the data from off on, nil outside of it.
func (d Data) From(off int) Data {
	if off < 0 || off >= len(d) {
		return nil
	}
	return d[off:]
}

// Slice returns n bytes from off on, or nil if there are not as many.
func (d Data) Slice(off, n int) Data {
	if off < 0 || n < 0 || off > len(d) || n > len(d)-off {
		return nil
	}
	return d[off : off+n : off+n]
}

// At16 returns the data that the 16-bit offset at i points to, nil if it is
// zero.
func (d Data) At16(i int) Data {
	if off := d.U16(i); off != 0 {
		return d.From(off)
	}
	return nil
}

// At32 returns the data that the 32-bit offset at i points to, nil if it is
// zero.
func (d Data) At32(i int) Data {
	if off := d.U32(i); off != 0 && uint64(off) < uint64(len(d)) {
		return d[off:]
	}
	return nil
}

// At24 returns the data that the 24-bit offset at i points to, nil if it is
// zero.
func (d Data) At24(i int) Data {
	if off := d.U24(i); off != 0 {
		return d.From(off)
	}
	return nil
}

// Count returns the 16-bit count at i, but not more than there are records of
// size bytes from start on.
func (d Data) Count(i, start, size int) int {
	return min(d.U16(i), max(len(d)-start, 0)/size)
}

// Tag returns the four letters at i.
func (d Data) Tag(i int) string {
	if s := d.Slice(i, 4); s != nil {
		return string(s)
	}
	return ""
}
