// Package system finds the fonts that are installed on the machine: by family
// and style, and for characters that a font lacks.
//
//	fonts := system.New()
//	query := system.Query{Families: []string{"Inter", system.SansSerif}, Weight: 500}
//	face, _ := fonts.Font(query)
//	style := forma.Style{Font: face, Fallback: fonts.Fallback(text, query, face), Size: 16}
//
// The directories of the platform are read on first use, and of each file only
// the tables that tell its names and style. A search for characters reads which
// ones a font has, and only a font that is used is read as a whole.
//
// What this package finds depends on the machine. The layout does not: with the
// same fonts it is the same everywhere.
package system

import (
	"cmp"
	"os"
	"slices"
	"strings"
	"sync"

	"github.com/timzifer/forma/font"
)

// Families that stand for a font of a kind, whatever the machine has.
const (
	SansSerif = "sans-serif"
	Serif     = "serif"
	Monospace = "monospace"
	Emoji     = "emoji"
)

// A Face is a font of the machine: a file, or one font of a collection.
type Face struct {
	// File is the file, and Index the font in it if it is a collection.
	File  string
	Index int
	// Family and Style are such as "Noto Sans" and "Bold", Full is such as "Noto
	// Sans Bold", and PostScript such as "NotoSans-Bold".
	Family, Style, Full, PostScript string
	// Weight is 400 for a regular font and 700 for a bold one, and Stretch the
	// width in percent of a normal one. A variable font has them from the lowest
	// to the highest.
	Weight, Stretch [2]float32
	Italic          bool
	Monospaced      bool
	Color           bool

	data *faceData
}

// A Query says what font is wanted. The zero value is a regular sans-serif.
type Query struct {
	// Families are names of families, in the order of preference. Case, spaces
	// and hyphens do not matter. A name can also be that of a single font, such as
	// "Noto Sans Bold" or "NotoSans-Bold". None is SansSerif.
	Families []string
	Weight   int     // zero is 400
	Stretch  float32 // in percent; zero is 100
	Italic   bool
	// Language is as in BCP 47, such as "ja". Fallback needs it to choose between
	// the forms that Han characters have in Japan, Korea and China. Without it,
	// the text decides.
	Language string
}

// Fonts are the fonts of some directories. The zero value has none. It is safe
// for several goroutines.
//
// It does not notice fonts that are installed later; another one does. The fonts
// it has returned stay in memory. But for Windows, large files are mapped into it, so a
// file must not be made shorter while it is in use; installers put a new file in its
// place, which does no harm.
type Fonts struct {
	dirs []string

	once     sync.Once
	faces    []Face
	byFamily map[string][]int
	byName   map[string]int

	mu    sync.Mutex
	files map[string]*file
}

// New returns the fonts that are installed on the machine and for the user. In a
// browser there are none.
func New() *Fonts { return NewDirs(platformDirs()...) }

// NewDirs returns the fonts in dirs and the directories below them.
func NewDirs(dirs ...string) *Fonts { return &Fonts{dirs: slices.Clone(dirs)} }

// Faces returns all fonts, in the order of the directories and files. The result
// must not be changed.
func (s *Fonts) Faces() []Face {
	s.load()
	return s.faces
}

// Families returns the names of the families, sorted, without those that the
// platform hides.
func (s *Fonts) Families() []string {
	var out []string
	for _, f := range s.Faces() {
		if !f.hidden() {
			out = append(out, f.Family)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// hidden reports whether the font is not meant to be chosen: those of macOS for
// its own interface, and those that have a box for every character.
func (f *Face) hidden() bool {
	return f.Family == "" || strings.HasPrefix(f.Family, ".") || f.placeholder()
}

func (f *Face) placeholder() bool {
	k := fold(f.Family)
	return strings.Contains(k, "lastresort") || strings.HasPrefix(k, "adobeblank") || strings.HasPrefix(k, "adobenotdef")
}

// Match returns the font that is closest to q: the first family there is, and of
// it the font that CSS would take: by width, then slope, then weight. ok is false
// if there is none of the families.
func (s *Fonts) Match(q Query) (f Face, ok bool) {
	s.load()
	i := s.match(q)
	if i < 0 {
		return Face{}, false
	}
	return s.faces[i], true
}

func (s *Fonts) match(q Query) int {
	families := q.Families
	if len(families) == 0 {
		families = []string{SansSerif}
	}
	for _, name := range families {
		k := fold(name)
		if list, ok := generic[strings.ToLower(name)]; ok {
			for _, name := range list {
				if faces := s.byFamily[fold(name)]; len(faces) > 0 {
					return s.closest(faces, q)
				}
			}
			continue
		}
		if faces := s.byFamily[k]; len(faces) > 0 {
			return s.closest(faces, q)
		}
		if i, ok := s.byName[k]; ok {
			return i
		}
	}
	return -1
}

// closest returns the best of some fonts of a family.
func (s *Fonts) closest(faces []int, q Query) int {
	return slices.MinFunc(faces, func(a, b int) int { return s.faces[a].compare(&s.faces[b], &q) })
}

// compare orders two fonts by how far they are from q.
func (f *Face) compare(g *Face, q *Query) int {
	a, b := f.distance(q), g.distance(q)
	return slices.Compare(a[:], b[:])
}

// distance follows CSS Fonts 4, section 5.2: less is better, and what comes first
// counts most.
func (f *Face) distance(q *Query) [3]float32 {
	stretch, weight := q.stretch(), q.weight()
	var d [3]float32
	// Narrow text prefers narrower fonts, wide text wider ones.
	d[0] = away(f.Stretch, stretch, stretch <= 100, 1000)
	if f.Italic != q.Italic {
		d[1] = 1
	}
	switch {
	case weight >= 400 && weight <= 500:
		switch {
		case f.Weight[0] > weight && f.Weight[0] <= 500:
			d[2] = f.Weight[0] - weight
		case f.Weight[1] < weight:
			d[2] = 1000 + weight - f.Weight[1]
		case f.Weight[0] > weight:
			d[2] = 2000 + f.Weight[0] - weight
		}
	default:
		d[2] = away(f.Weight, weight, weight < 400, 1000)
	}
	return d
}

// away returns how far v is from a range, and much more if the range is on the
// wrong side.
func away(r [2]float32, v float32, below bool, more float32) float32 {
	switch {
	case v < r[0] && below:
		return more + r[0] - v
	case v < r[0]:
		return r[0] - v
	case v > r[1] && below:
		return v - r[1]
	case v > r[1]:
		return more + v - r[1]
	}
	return 0
}

func (q *Query) weight() float32 {
	if q.Weight == 0 {
		return 400
	}
	return float32(q.Weight)
}

func (q *Query) stretch() float32 { return cmp.Or(q.Stretch, 100) }

// Font returns the font that Match finds, a variable one at the weight, width
// and slope of q. ok is false if there is none or its file cannot be read. The
// same query gives the same font again, which engines need to remember glyphs.
func (s *Fonts) Font(q Query) (f *font.Font, ok bool) {
	s.load()
	i := s.match(q)
	if i < 0 {
		return nil, false
	}
	f = s.open(i, &q)
	return f, f != nil
}

// Open returns the font of a face, a variable one at its default position.
func (s *Fonts) Open(f Face) (*font.Font, error) {
	file := s.file(f.File)
	if file.err != nil {
		return nil, file.err
	}
	if f.Index < 0 || f.Index >= len(file.fonts) {
		return nil, os.ErrNotExist
	}
	return file.fonts[f.Index], nil
}

// A file is a font file that was read.
type file struct {
	once  sync.Once
	fonts []*font.Font
	err   error

	mu     sync.Mutex
	placed map[place]*font.Font
}

// place is a position of a variable font.
type place struct {
	index                    int
	wght, wdth, slnt, italic float32
}

func (s *Fonts) file(path string) *file {
	s.mu.Lock()
	if s.files == nil {
		s.files = map[string]*file{}
	}
	f := s.files[path]
	if f == nil {
		f = new(file)
		s.files[path] = f
	}
	s.mu.Unlock()
	f.once.Do(func() {
		var data []byte
		if data, f.err = readFile(path); f.err == nil {
			f.fonts, f.err = font.ParseCollection(data)
		}
	})
	return f
}

// open returns face i as q wants it, or nil.
func (s *Fonts) open(i int, q *Query) *font.Font {
	face := &s.faces[i]
	f, err := s.Open(*face)
	if err != nil {
		return nil
	}
	if len(f.Axes()) == 0 {
		return f
	}
	p := place{index: face.Index}
	var vars []font.Variation
	for _, a := range f.Axes() {
		v := a.Default
		switch a.Tag {
		case "wght":
			v = min(max(q.weight(), a.Min), a.Max)
			p.wght = v
		case "wdth":
			v = min(max(q.stretch(), a.Min), a.Max)
			p.wdth = v
		case "ital":
			if q.Italic {
				v = a.Max
			}
			p.italic = v
		case "slnt":
			// Down to the right is less than zero.
			if q.Italic && a.Min < 0 {
				v = max(a.Min, min(a.Default, -12))
			}
			p.slnt = v
		default:
			continue
		}
		if v != a.Default {
			vars = append(vars, font.Variation{Tag: a.Tag, Value: v})
		}
	}
	if len(vars) == 0 {
		return f
	}
	file := s.file(face.File)
	file.mu.Lock()
	defer file.mu.Unlock()
	if g := file.placed[p]; g != nil {
		return g
	}
	if file.placed == nil {
		file.placed = map[place]*font.Font{}
	}
	g := f.Instance(vars...)
	file.placed[p] = g
	return g
}

// fold returns a name as names are compared.
func fold(s string) string {
	return strings.Map(func(r rune) rune {
		switch r {
		case ' ', '-', '_', '\u3000':
			return -1
		}
		return r
	}, strings.ToLower(s))
}
