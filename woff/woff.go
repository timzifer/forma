// Package woff unpacks fonts for the web, WOFF and WOFF2, so that package font
// can read them.
//
// It is a package of its own because of its size: the format Brotli of WOFF2
// comes with a dictionary of 120 KB.
//
// Damaged data gives an error, never a panic.
package woff

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"errors"
	"io"
	"slices"

	"github.com/timzifer/forma/internal/be"
)

// MaxSize is the largest font that Decode makes, in bytes.
const MaxSize = 64 << 20

var (
	errDamaged = errors.New("woff: damaged font")
	errLarge   = errors.New("woff: font too large")
)

// Is reports whether data is a font in WOFF or WOFF2.
func Is(data []byte) bool {
	t := be.Data(data).Tag(0)
	return t == "wOFF" || t == "wOF2"
}

// Decode returns the TrueType or OpenType font, or the collection of them, that
// is packed in data. Data in another format is returned as it is.
func Decode(data []byte) ([]byte, error) {
	switch be.Data(data).Tag(0) {
	case "wOFF":
		return decode1(data)
	case "wOF2":
		return decode2(data)
	}
	return data, nil
}

// A table is a table of the font to write.
type table struct {
	tag    uint32
	data   []byte
	offset int
	sum    uint32
}

const headTag = 'h'<<24 | 'e'<<16 | 'a'<<8 | 'd'

func pad(n int) int { return (n + 3) &^ 3 }

// checksum sums up data as numbers of 32 bits.
func checksum(data []byte) uint32 {
	var sum uint32
	for len(data) >= 4 {
		sum += binary.BigEndian.Uint32(data)
		data = data[4:]
	}
	var rest [4]byte
	copy(rest[:], data)
	return sum + binary.BigEndian.Uint32(rest[:])
}

// A face is a font of the file: the numbers of its tables.
type face struct {
	flavor uint32
	tables []int
}

// build writes a font, or a collection of them that share tables.
func build(tables []table, faces []face, collection bool) ([]byte, error) {
	size := 0
	if collection {
		size = 12 + 4*len(faces)
	}
	starts := make([]int, len(faces))
	for i, f := range faces {
		starts[i] = size
		size += 12 + 16*len(f.tables)
	}
	for i := range tables {
		t := &tables[i]
		t.offset = size
		if size += pad(len(t.data)); size > MaxSize {
			return nil, errLarge
		}
		if t.tag == headTag && len(t.data) >= 12 {
			t.data = slices.Clone(t.data)
			clear(t.data[8:12]) // set below
		}
		t.sum = checksum(t.data)
	}
	out := make([]byte, 0, size)
	u16 := func(v int) { out = binary.BigEndian.AppendUint16(out, uint16(v)) }
	u32 := func(v uint32) { out = binary.BigEndian.AppendUint32(out, v) }
	if collection {
		u32('t'<<24 | 't'<<16 | 'c'<<8 | 'f')
		u32(0x00010000)
		u32(uint32(len(faces)))
		for _, s := range starts {
			u32(uint32(s))
		}
	}
	for _, f := range faces {
		n := len(f.tables)
		power := 0
		for 2<<power <= n {
			power++
		}
		u32(f.flavor)
		u16(n)
		u16(16 << power)
		u16(power)
		u16(16*n - 16<<power)
		slices.SortStableFunc(f.tables, func(a, b int) int {
			if tables[a].tag < tables[b].tag {
				return -1
			} else if tables[a].tag > tables[b].tag {
				return 1
			}
			return 0
		})
		for _, k := range f.tables {
			t := &tables[k]
			u32(t.tag)
			u32(t.sum)
			u32(uint32(t.offset))
			u32(uint32(len(t.data)))
		}
	}
	for i := range tables {
		out = append(out, tables[i].data...)
		out = append(out, 0, 0, 0)[:pad(len(out))]
	}
	if !collection {
		for i := range tables {
			if t := &tables[i]; t.tag == headTag && len(t.data) >= 12 {
				binary.BigEndian.PutUint32(out[t.offset+8:], 0xB1B0AFBA-checksum(out))
				break
			}
		}
	}
	return out, nil
}

func decode1(data []byte) ([]byte, error) {
	d := be.Data(data)
	n := d.U16(12)
	if n == 0 || len(d) < 44+20*n {
		return nil, errDamaged
	}
	f := face{flavor: d.U32(4)}
	var tables []table
	left := MaxSize
	for i := range n {
		e := d[44+20*i:]
		off, packed, size := int64(e.U32(4)), int64(e.U32(8)), int64(e.U32(12))
		if packed > size || off+packed > int64(len(d)) {
			return nil, errDamaged
		}
		if size > int64(left) {
			return nil, errLarge
		}
		left -= int(size)
		b := data[off : off+packed]
		if packed < size {
			z, err := zlib.NewReader(bytes.NewReader(b))
			if err != nil {
				return nil, errDamaged
			}
			// size is only what the file says: take memory for what is there.
			b, err = io.ReadAll(io.LimitReader(z, size+1))
			if err != nil || int64(len(b)) != size {
				return nil, errDamaged
			}
		}
		tables = append(tables, table{tag: e.U32(0), data: b})
		f.tables = append(f.tables, i)
	}
	return build(tables, []face{f}, false)
}
