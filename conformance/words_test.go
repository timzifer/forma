package conformance

import (
	"bytes"
	"encoding/json"
	"math/rand/v2"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"unicode"
	"unicode/utf16"

	"github.com/timzifer/forma"
	"github.com/timzifer/forma/font"
	"github.com/timzifer/forma/segment"
	"github.com/timzifer/forma/words"
	"github.com/timzifer/forma/words/burmese"
	"github.com/timzifer/forma/words/khmer"
	"github.com/timzifer/forma/words/lao"
	"github.com/timzifer/forma/words/thai"
)

// TestWords compares the words of Thai, Lao, Khmer and Burmese with ICU.
func TestWords(t *testing.T) {
	t.Parallel()
	r := rand.New(rand.NewPCG(*seed, 21))
	type text struct {
		dict *segment.Dictionary
		s    string
	}
	var texts []text
	var in [][2]string
	for _, l := range []struct {
		lang   string
		dict   *segment.Dictionary
		lo, hi rune
		real   []string
	}{
		{"th", thai.Dictionary, 0x0E01, 0x0E4E, []string{
			"มนุษย์ทั้งหลายเกิดมามีอิสระและเสมอภาคกันในเกียรติศักดิ์และสิทธิ ต่างมีเหตุผลและมโนธรรม และควรปฏิบัติต่อกันด้วยเจตนารมณ์แห่งภราดรภาพ",
			"กรุงเทพฯเป็นเมืองหลวงของประเทศไทย เด็กๆชอบไปเที่ยวทะเลบ่อยๆ ฯลฯ",
		}},
		{"lo", lao.Dictionary, 0x0E81, 0x0EDD, []string{
			"ມະນຸດທຸກຄົນເກີດມາມີກຽດສັກສີ ສິດທິ ເສລີພາບ ແລະຄວາມສະເໝີພາບເທົ່າທຽມກັນ",
		}},
		{"km", khmer.Dictionary, 0x1780, 0x17D2, []string{
			"មនុស្សទាំងអស់កើតមកមានសេរីភាពនិងសមភាពក្នុងផ្នែកសេចក្ដីថ្លៃថ្នូរនិងសិទ្ធិ",
		}},
		{"my", burmese.Dictionary, 0x1000, 0x104F, []string{
			"လူတိုင်းသည်တူညီလွတ်လပ်သောဂုဏ်သိက္ခာဖြင့်လည်းကောင်း၊တူညီလွတ်လပ်သောအခွင့်အရေးများဖြင့်လည်းကောင်းမွေးဖွားလာသူများဖြစ်သည်။",
		}},
	} {
		add := func(s string) {
			texts, in = append(texts, text{l.dict, s}), append(in, [2]string{l.lang, s})
		}
		for _, s := range l.real {
			add(s)
		}
		list := slices.Collect(l.dict.Words())
		for i := range 3000 {
			var b strings.Builder
			for range 2 + r.IntN(20) {
				switch k := r.IntN(30); {
				case k == 0:
					b.WriteByte(' ')
				case k == 1:
					b.WriteString([]string{"abc", "12", ", ", "(", "\u200b", "๑๒", "ๆ", "ฯ"}[r.IntN(8)])
				case k < 2+i%4*3: // no word, in most texts
					b.WriteRune(l.lo + rune(r.IntN(int(l.hi-l.lo)+1)))
				case k < 14 && i%4 != 0: // a part of a word
					w := []rune(list[r.IntN(len(list))])
					b.WriteString(string(w[:1+r.IntN(len(w))]))
				default:
					b.WriteString(list[r.IntN(len(list))])
				}
			}
			// ICU looks for words from a mark on that stands on a digit or a letter of
			// another script. No text has that.
			strange := false
			last := ' '
			for _, r := range b.String() {
				strange = strange || unicode.Is(unicode.M, r) && !l.dict.Knows(last) && last != ' '
				last = r
			}
			if !strange {
				add(b.String())
			}
		}
	}
	data, _ := json.Marshal(in)
	cmd := exec.Command("node", "oracle/words.js")
	cmd.Stdin = bytes.NewReader(data)
	out, err := cmd.Output()
	if err != nil {
		lack(t, "no node:", err)
	}
	var res struct {
		Version string
		Words   [][]int
	}
	if err := json.Unmarshal(out, &res); err != nil {
		t.Fatal(err)
	}
	t.Log("ICU", res.Version)
	places, wrong := 0, 0
	for i, x := range texts {
		g := segment.Segmenter{Dictionaries: []*segment.Dictionary{x.dict}}
		breaks := g.Breaks(nil, x.s)
		var plain segment.Segmenter
		rules := plain.Breaks(nil, x.s)
		want := map[int]bool{} // in bytes
		at, k := 0, 0
		for j, c := range x.s {
			if k < len(res.Words[i]) && res.Words[i][k] == at {
				want[j] = true
				k++
			}
			at += utf16.RuneLen(c)
		}
		letter := false // whether the run has more than marks
		var got, ref strings.Builder
		bad := false
		for j, c := range x.s {
			// Next to other text the rules decide, which ICU changes. A mark belongs
			// to the character before it, whatever that is.
			if letter && x.dict.Knows(c) {
				places++
				// ICU can break within a character.
				w := want[j] && breaks[j]&segment.Grapheme != 0
				line := w || rules[j]&segment.Line != 0
				if (breaks[j]&segment.Word != 0) != w || (breaks[j]&segment.Line != 0) != line {
					bad = true
				}
			}
			if breaks[j]&segment.Word != 0 {
				got.WriteByte('|')
			}
			if want[j] {
				ref.WriteByte('|')
			}
			got.WriteRune(c)
			ref.WriteRune(c)
			letter = x.dict.Knows(c) && (letter || !unicode.Is(unicode.M, c))
		}

		if bad {
			if wrong++; wrong <= 10 {
				t.Errorf("%s\n got %s\nwant %s", in[i][0], got.String(), ref.String())
			}
		}
	}
	t.Log(len(texts), "texts,", places, "places,", wrong, "texts differ")
}

// TestLayoutWords compares lines in Thai and Burmese with Chromium, which has smaller
// dictionaries of its own for Lao and Khmer.
func TestLayoutWords(t *testing.T) {
	r := rand.New(rand.NewPCG(*seed, 22))
	var fonts []browserFont
	var loaded []*font.Font
	for _, n := range []string{"NotoSansThai", "NotoSansMyanmar"} {
		p := notoDir + n + "-Regular.ttf"
		data, err := os.ReadFile(p)
		if err != nil {
			lack(t, "no Noto fonts:", err)
		}
		f, err := font.Parse(data)
		if err != nil {
			t.Fatal(err)
		}
		fonts, loaded = append(fonts, browserFont{n, p}), append(loaded, f)
	}
	var cases []browserCase
	all := words.All()
	for _, k := range []int{0, 3} {
		list := slices.Collect(all[k].Words())
		for range 400 {
			var b strings.Builder
			for range 2 + r.IntN(20) {
				if r.IntN(8) == 0 && b.Len() > 0 {
					b.WriteByte(' ')
				}
				b.WriteString(list[r.IntN(len(list))])
			}
			c := browserCase{Text: b.String(), Size: 16, Width: float32(120 + r.IntN(400))}
			c.style = forma.Style{Font: loaded[0], Fallback: loaded[1:], Size: 16}
			c.p.Width = c.Width
			cases = append(cases, c)
		}
	}
	e := forma.Engine{Dictionaries: all}
	bad := 0
	for i, want := range browse(t, fonts, cases) {
		c := &cases[i]
		if msg := compareLayout(e.Layout(c.Text, c.style, c.p), c, &want); msg != "" {
			if bad++; bad <= 5 {
				t.Logf("%d: %s\n%q\nwidth %g", i, msg, c.Text, c.Width)
			}
		}
	}
	if t.Logf("%d of %d differ", bad, len(cases)); bad*100 > len(cases) {
		t.Error("too many differences")
	}
}
