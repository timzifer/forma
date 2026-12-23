package main

import (
	"log"
	"strings"
)

var positions = []string{
	"posStart", "posReph", "posPreM", "posPreC", "posBaseC", "posAfterMain", "posAboveC", "posBeforeSub",
	"posBelowC", "posAfterSub", "posBeforePost", "posPostC", "posAfterPost", "posSMVD", "posEnd",
}

// place turns AFTER_SUB into posAfterSub.
func place(s string) string {
	if s == "SMVD" {
		return "posSMVD"
	}
	out := "pos"
	for _, p := range strings.Split(s, "_") {
		out += p[:1] + strings.ToLower(p[1:])
	}
	return out
}

// indicTable gives characters their category and position.
func indicTable(syllabic, positional, blocks map[rune]string) map[rune][2]string {
	out := map[rune][2]string{}
	block := func(r rune) string { return get(blocks, r, "No_Block") }
	for _, m := range []map[rune]string{syllabic, positional} {
		for r := range m {
			if r != 0xA0 && r != 0x25CC && !in(block(r), blocksOfIndic...) {
				continue
			}
			cat := indicCategory[get(syllabic, r, "Other")]
			pos := get(positional, r, "Not_Applicable")
			if cat == "SM" && pos == "Not_Applicable" {
				cat = "SMPst"
			}
			if cat == "" || indicPosition[pos] == "" {
				log.Fatalf("%X: %s, %s", r, get(syllabic, r, "Other"), pos)
			}
			out[r] = [2]string{cat, indicPosition[pos]}
		}
	}
	for r, cat := range indicOverrides {
		pos := "END"
		if v, ok := out[r]; ok {
			pos = v[1]
		}
		out[r] = [2]string{cat, pos}
	}
	for r, v := range out {
		cat, pos := v[0], v[1]
		if !in(cat, "CM", "SM", "RS", "H", "M", "MPst") {
			pos = "END"
		}
		switch {
		case in(cat, "C", "CS", "Ra", "CM", "V", "PLACEHOLDER", "DOTTEDCIRCLE"):
			pos = "BASE_C"
		case in(cat, "M", "MPst"):
			if b := block(r); strings.HasPrefix(b, "Khmer") || strings.HasPrefix(b, "Myanmar") {
				cat = map[string]string{"PRE_C": "VPre", "ABOVE_C": "VAbv", "BELOW_C": "VBlw", "POST_C": "VPst"}[pos]
			} else {
				pos = matraPosition(r, pos, b)
			}
		case in(cat, "SM", "SMPst", "VD", "A", "Symbol"):
			pos = "SMVD"
		}
		out[r] = [2]string{cat, pos}
	}
	for r, pos := range map[rune]string{
		0x0A51: "BELOW_C",
		0x0B01: "BEFORE_SUB", // Oriya Bindu is so in the specification
	} {
		out[r] = [2]string{out[r][0], pos}
	}
	return out
}

func matraPosition(r rune, pos, block string) string {
	type places struct{ right, top, bottom string }
	p, ok := map[string]places{
		"Devanagari": {"AFTER_SUB", "AFTER_SUB", "AFTER_SUB"},
		"Bengali":    {"AFTER_POST", "AFTER_SUB", "AFTER_SUB"},
		"Gurmukhi":   {"AFTER_POST", "AFTER_POST", "AFTER_POST"},
		"Gujarati":   {"AFTER_POST", "AFTER_SUB", "AFTER_POST"},
		"Oriya":      {"AFTER_POST", "AFTER_MAIN", "AFTER_SUB"},
		"Tamil":      {"AFTER_POST", "AFTER_SUB", "AFTER_POST"},
		"Telugu":     {"AFTER_SUB", "BEFORE_SUB", "BEFORE_SUB"},
		"Kannada":    {"AFTER_SUB", "BEFORE_SUB", "BEFORE_SUB"},
		"Malayalam":  {"AFTER_POST", "AFTER_SUB", "AFTER_POST"},
	}[block]
	if !ok {
		p = places{"AFTER_SUB", "AFTER_SUB", "AFTER_SUB"}
	}
	if block == "Telugu" && r <= 0xC42 || block == "Kannada" && (r < 0xCC3 || r > 0xCD6) {
		p.right = "BEFORE_SUB"
	}
	switch pos {
	case "PRE_C":
		return "PRE_M"
	case "POST_C":
		return p.right
	case "ABOVE_C":
		return p.top
	case "BELOW_C":
		return p.bottom
	}
	log.Fatalf("%X: matra at %s", r, pos)
	return ""
}

// useTable returns the category of a character in the Universal Shaping
// Engine, as gen-use-table.py of HarfBuzz finds it.
func useTable(syllabic, positional map[rune]string) func(rune) string {
	property(syllabic, own("ms-use/IndicSyllabicCategory-Additional.txt"))
	property(positional, own("ms-use/IndicPositionalCategory-Additional.txt"))
	for r, v := range syllabic {
		if v == "Consonant_Final_Modifier" {
			syllabic[r] = "Syllable_Modifier"
		}
	}
	for r, v := range positional {
		if v == "NA" {
			positional[r] = "Not_Applicable"
		}
	}
	joining := map[rune]string{}
	each(fetch("ArabicShaping.txt"), func(r, _ rune, f []string) { joining[r] = f[1] })
	ignorable := map[rune]string{}
	each(fetch("DerivedCoreProperties.txt"), func(lo, hi rune, f []string) {
		for r := lo; r <= hi; r++ {
			if f[0] == "Default_Ignorable_Code_Point" {
				ignorable[r] = f[0]
			}
		}
	})
	scripts := property(map[rune]string{}, fetch("Scripts.txt"))
	category := map[rune]string{}
	first := rune(0)
	for line := range strings.Lines(fetch("UnicodeData.txt")) {
		f := strings.Split(line, ";")
		r := hex(f[0])
		if strings.HasSuffix(f[1], "First>") {
			first = r
			continue
		}
		if !strings.HasSuffix(f[1], "Last>") {
			first = r
		}
		for ; first <= r; first++ {
			category[first] = f[2]
		}
	}
	return func(r rune) string {
		syl, a := syllabic[r]
		pos, b := positional[r]
		jt, c := joining[r]
		_, ign := ignorable[r]
		if !(a || b || c || ign) || in(scripts[r], "Arabic", "Lao", "Samaritan", "Syriac", "Thai") {
			return "O"
		}
		if !a {
			syl = "Other"
		}
		if !b {
			pos = "Not_Applicable"
		}
		return useCategory(r, syl, pos, jt, get(category, r, "Cn"), ign)
	}
}

func useCategory(r rune, syl, pos, jt, gc string, ign bool) string {
	switch {
	case 0x1CE2 <= r && r <= 0x1CE8:
		syl = "Cantillation_Mark"
	case 0x0F18 <= r && r <= 0x0F19 || 0x0F3E <= r && r <= 0x0F3F:
		syl = "Vowel_Dependent"
	case r == 0x1CED:
		syl = "Tone_Mark"
	case r == 0x11302 || r == 0x11303 || r == 0x114C1 || 0x1CF8 <= r && r <= 0x1CF9,
		0x1112A <= r && r <= 0x1112B || 0x11131 <= r && r <= 0x11132:
		pos = "Top"
	}
	letter := gc == "Lo"
	cgj := syl == "Joiner" || ign && in(gc, "Mc", "Me", "Mn")
	use := ""
	switch {
	case in(syl, "Number", "Consonant", "Consonant_Head_Letter", "Tone_Letter", "Vowel_Independent"),
		in(jt, "C", "D", "L", "R") && syl != "Joiner",
		letter && in(syl, "Avagraha", "Bindu", "Consonant_Final", "Consonant_Medial", "Consonant_Subjoined", "Vowel", "Vowel_Dependent"):
		return "B"
	case syl == "Brahmi_Joining_Number":
		return "N"
	case syl == "Consonant_Placeholder", r == 0x2015, r == 0x2022, 0x25FB <= r && r <= 0x25FE:
		return "GB"
	case cgj:
		return "CGJ"
	case ign && syl == "Other" && r != 0x115F && r != 0x1160 && r != 0x3164 && r != 0xFFA0 && !(0x1BCA0 <= r && r <= 0x1BCA3), gc == "Cn":
		return "WJ"
	case r == 0x0DCA:
		return "HVM"
	case r == 0x1A60:
		return "Sk"
	case in(syl, "Consonant_Final", "Consonant_Succeeding_Repha"):
		use = "F"
	case syl == "Syllable_Modifier":
		use = "FM"
	case in(syl, "Consonant_Medial", "Consonant_Initial_Postfixed"):
		use = "M"
	case in(syl, "Nukta", "Gemination_Mark", "Consonant_Killer"):
		use = "CM"
	case in(syl, "Pure_Killer", "Vowel", "Vowel_Dependent"):
		use = "V"
	case in(syl, "Tone_Mark", "Cantillation_Mark", "Register_Shifter", "Visarga", "Bindu"):
		use = "VM"
	case syl == "Symbol_Modifier":
		use = "SM"
	default:
		use = map[string]string{
			"Consonant_Subjoined": "SUB", "Consonant_With_Stacker": "CS", "Virama": "H", "Number_Joiner": "HN",
			"Hieroglyph": "G", "Hieroglyph_Joiner": "J", "Hieroglyph_Mirror": "HR", "Hieroglyph_Modifier": "HM",
			"Hieroglyph_Mark_Begin": "SB", "Hieroglyph_Segment_Begin": "SB",
			"Hieroglyph_Mark_End": "SE", "Hieroglyph_Segment_End": "SE",
			"Invisible_Stacker": "IS", "Non_Joiner": "ZWNJ", "Reordering_Killer": "RK",
			"Consonant_Preceding_Repha": "R", "Consonant_Prefixed": "R",
			"Consonant_Dead": "O", "Modifying_Letter": "O", "Other": "O", "Avagraha": "O", "Cantillation": "O",
		}[syl]
		if use == "" || syl == "Avagraha" && gc != "Po" {
			log.Fatalf("%X: %s, %s, %s", r, syl, pos, gc)
		}
		return use
	}
	side := map[string]map[string]string{
		"F": {"Top": "Abv", "Bottom": "Blw", "Right": "Pst"},
		"M": {"Top": "Abv", "Bottom": "Blw", "Bottom_And_Left": "Blw", "Bottom_And_Right": "Blw", "Right": "Pst",
			"Left": "Pre", "Top_And_Bottom_And_Left": "Pre"},
		"CM": {"Top": "Abv", "Bottom": "Blw", "Overstruck": "Blw"},
		"V": {"Top": "Abv", "Top_And_Bottom": "Abv", "Top_And_Bottom_And_Right": "Abv", "Top_And_Right": "Abv",
			"Bottom": "Blw", "Overstruck": "Blw", "Bottom_And_Right": "Blw", "Right": "Pst",
			"Left": "Pre", "Top_And_Left": "Pre", "Top_And_Left_And_Right": "Pre", "Left_And_Right": "Pre"},
		"VM": {"Top": "Abv", "Bottom": "Blw", "Overstruck": "Blw", "Right": "Pst", "Left": "Pre"},
		"SM": {"Top": "Abv", "Bottom": "Blw"},
		"FM": {"Top": "Abv", "Bottom": "Blw", "Not_Applicable": "Pst"},
	}[use][pos]
	if side == "" {
		log.Fatalf("%X: %s at %s", r, use, pos)
	}
	return use + side
}
