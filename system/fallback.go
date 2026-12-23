package system

import (
	"cmp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/timzifer/forma/font"
	"github.com/timzifer/forma/internal/ucd"
	"github.com/timzifer/forma/segment"
)

// Fallback returns fonts for what of the text the fonts in have cannot show, for
// use as forma.Style.Fallback. Characters that no font of the machine has are
// left out.
//
// The families of q come first, then those that the platforms use for a script,
// then any font that has the characters. The first call for a character that is
// in none of the usual fonts looks into all fonts of the machine.
func (s *Fonts) Fallback(text string, q Query, have ...*font.Font) []*font.Font {
	s.load()
	have = slices.DeleteFunc(slices.Clone(have), func(f *font.Font) bool { return f == nil })
	var out []*font.Font
	var used []int
	lang := ""
	asked := map[string]bool{}
	for len(text) > 0 {
		n := max(segment.NextGrapheme(text), 1)
		c := text[:n]
		rest := text
		text = text[n:]
		r, _ := utf8.DecodeRuneInString(c)
		if r < 0x20 || asked[c] {
			continue
		}
		picture := ucd.IsPicture(c)
		if slices.ContainsFunc(have, func(f *font.Font) bool {
			return (!picture || f.HasColor()) && ucd.Covered(func(r rune) bool { return f.Glyph(r) != 0 }, c)
		}) || slices.ContainsFunc(used, func(i int) bool { return s.faces[i].shows(c, picture) }) {
			continue
		}
		asked[c] = true
		if lang == "" {
			lang = language(q.Language, rest)
		}
		w := want{q: &q, character: c, script: ucd.Lookup(r).Script, lang: lang, picture: picture}
		if i, f := s.find(&w, used); f != nil {
			used, out = append(used, i), append(out, f)
		}
	}
	return out
}

// shows reports whether the font has a character, for a picture in colour.
func (f *Face) shows(c string, picture bool) bool {
	return (!picture || f.Color) && ucd.Covered(f.characters().has, c)
}

// want is a search for a character.
type want struct {
	q         *Query
	character string
	script    ucd.Script
	lang      string // for Han
	picture   bool
}

// find returns the best font for a character, or nil.
func (s *Fonts) find(w *want, used []int) (int, *font.Font) {
	if i, f := s.search(w, used, w.picture); f != nil || !w.picture {
		return i, f
	}
	// Better a picture without colours than nothing.
	return s.search(w, used, false)
}

func (s *Fonts) search(w *want, used []int, colored bool) (int, *font.Font) {
	try := func(faces []int) (int, *font.Font) {
		faces = slices.DeleteFunc(slices.Clone(faces), func(i int) bool {
			f := &s.faces[i]
			return slices.Contains(used, i) || f.placeholder() || !f.shows(w.character, colored)
		})
		for len(faces) > 0 {
			i := s.closest(faces, *w.q)
			if f := s.open(i, w.q); f != nil {
				return i, f
			}
			faces = slices.DeleteFunc(faces, func(k int) bool { return k == i })
		}
		return -1, nil
	}
	lists := [3][]string{w.q.Families, w.usual(), nil}
	if !w.picture {
		lists[2] = generic[w.kind()]
	}
	for _, list := range lists {
		for _, name := range list {
			names := []string{name}
			if g, ok := generic[strings.ToLower(name)]; ok {
				names = g
			}
			for _, name := range names {
				if i, f := try(s.byFamily[fold(name)]); f != nil {
					return i, f
				}
			}
		}
	}
	// Any font. All are looked into at once, as reading them takes most time.
	each(len(s.faces), func(i int) { s.faces[i].characters() })
	var all []int
	for i := range s.faces {
		if f := &s.faces[i]; !slices.Contains(used, i) && !f.placeholder() && f.shows(w.character, colored) {
			all = append(all, i)
		}
	}
	slices.SortStableFunc(all, func(a, b int) int {
		f, g := &s.faces[a], &s.faces[b]
		return cmp.Or(
			cmp.Compare(w.strange(f), w.strange(g)),
			f.compare(g, w.q),
			strings.Compare(f.Family, g.Family),
		)
	})
	for _, i := range all {
		if f := s.open(i, w.q); f != nil {
			return i, f
		}
	}
	return -1, nil
}

// kind returns what kind of font the text is in.
func (w *want) kind() string {
	for _, name := range w.q.Families {
		switch k := strings.ToLower(name); k {
		case Serif, Monospace:
			return k
		}
	}
	return SansSerif
}

// strange says how little a font is meant for a character, 0 if it is.
func (w *want) strange(f *Face) int {
	n := 0
	if strings.HasPrefix(f.Family, ".") || strings.Contains(fold(f.Family), "unifont") {
		n += 8
	}
	if f.Color && !w.picture {
		n += 4
	}
	if f.Monospaced != (w.kind() == Monospace) {
		n += 3
	}
	if hanLike(w.script) {
		// Which form of the characters a font has, its code pages tell.
		const all = 1<<17 | 1<<18 | 1<<19 | 1<<20 | 1<<21
		own := map[string]uint32{"ja": 1 << 17, "zh-Hans": 1 << 18, "ko": 1<<19 | 1<<21, "zh-Hant": 1 << 20, "zh-HK": 1 << 20}[w.lang]
		switch marks := f.characters().marks[0] & all; {
		case marks&own == 0:
			n += 2
		case marks&^own != 0:
			n++
		}
	}
	return n
}

func hanLike(s ucd.Script) bool {
	return s == ucd.Han || s == ucd.Hiragana || s == ucd.Katakana || s == ucd.Bopomofo || s == ucd.Hangul
}

// language returns whose forms of Han characters a text wants.
func language(tag, text string) string {
	parts := strings.Split(strings.ToLower(strings.ReplaceAll(tag, "_", "-")), "-")
	has := func(s string) bool { return slices.Contains(parts[1:], s) }
	switch parts[0] {
	case "ja", "ko":
		return parts[0]
	case "yue":
		if has("hans") || has("cn") {
			return "zh-Hans"
		}
		return "zh-HK"
	case "zh", "cmn":
		switch {
		case has("hans"):
			return "zh-Hans"
		case has("hk") || has("mo"):
			return "zh-HK"
		case has("hant") || has("tw"):
			return "zh-Hant"
		}
		return "zh-Hans"
	}
	for _, r := range text {
		if r < 0x1100 {
			continue
		}
		switch ucd.Lookup(r).Script {
		case ucd.Hiragana, ucd.Katakana:
			return "ja"
		case ucd.Hangul:
			return "ko"
		case ucd.Bopomofo:
			return "zh-Hant"
		}
	}
	return "zh-Hans"
}

// usual returns the families that are usual for the character.
func (w *want) usual() []string {
	if w.picture {
		return generic[Emoji]
	}
	key := w.script.Tag()
	if hanLike(w.script) {
		key = w.lang
		switch w.script {
		case ucd.Hiragana, ucd.Katakana:
			key = "ja"
		case ucd.Hangul:
			key = "ko"
		}
	}
	if w.kind() == Serif {
		if list, ok := serifs[key]; ok {
			return append(slices.Clip(list), scripts[key]...)
		}
	}
	return scripts[key]
}
