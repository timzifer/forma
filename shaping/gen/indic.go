package main

// This file is the data of gen-indic-table.py of HarfBuzz: how the properties of
// Unicode become the categories and positions of the shapers, and where the two
// do not agree.

var blocksOfIndic = []string{
	"Basic Latin",
	"Latin-1 Supplement",
	"Devanagari",
	"Bengali",
	"Gurmukhi",
	"Gujarati",
	"Oriya",
	"Tamil",
	"Telugu",
	"Kannada",
	"Malayalam",
	"Myanmar",
	"Khmer",
	"Vedic Extensions",
	"General Punctuation",
	"Superscripts and Subscripts",
	"Devanagari Extended",
	"Myanmar Extended-B",
	"Myanmar Extended-A",
	"Myanmar Extended-C",
}

var indicCategory = map[string]string{
	"Other":                       "X",
	"Avagraha":                    "Symbol",
	"Bindu":                       "SM",
	"Brahmi_Joining_Number":       "PLACEHOLDER", // Don't care.
	"Cantillation_Mark":           "A",
	"Consonant":                   "C",
	"Consonant_Dead":              "C",
	"Consonant_Final":             "CM",
	"Consonant_Head_Letter":       "C",
	"Consonant_Initial_Postfixed": "C", // TODO
	"Consonant_Killer":            "M", // U+17CD only.
	"Consonant_Medial":            "CM",
	"Consonant_Placeholder":       "PLACEHOLDER",
	"Consonant_Preceding_Repha":   "Repha",
	"Consonant_Prefixed":          "X", // Don't care.
	"Consonant_Subjoined":         "CM",
	"Consonant_Succeeding_Repha":  "CM",
	"Consonant_With_Stacker":      "CS",
	"Gemination_Mark":             "SM", // https://github.com/harfbuzz/harfbuzz/issues/552
	"Invisible_Stacker":           "H",
	"Joiner":                      "ZWJ",
	"Modifying_Letter":            "X",
	"Non_Joiner":                  "ZWNJ",
	"Nukta":                       "N",
	"Number":                      "PLACEHOLDER",
	"Number_Joiner":               "PLACEHOLDER", // Don't care.
	"Pure_Killer":                 "M",           // Is like a vowel matra.
	"Register_Shifter":            "RS",
	"Syllable_Modifier":           "SM",
	"Tone_Letter":                 "X",
	"Tone_Mark":                   "N",
	"Virama":                      "H",
	"Visarga":                     "SM",
	"Vowel":                       "V",
	"Vowel_Dependent":             "M",
	"Vowel_Independent":           "V",
}

var indicPosition = map[string]string{
	"Not_Applicable": "END",

	"Left":   "PRE_C",
	"Top":    "ABOVE_C",
	"Bottom": "BELOW_C",
	"Right":  "POST_C",

	// These should resolve to the position of the last part of the split sequence.
	"Bottom_And_Right":         "POST_C",
	"Left_And_Right":           "POST_C",
	"Top_And_Bottom":           "BELOW_C",
	"Top_And_Bottom_And_Left":  "BELOW_C",
	"Top_And_Bottom_And_Right": "POST_C",
	"Top_And_Left":             "ABOVE_C",
	"Top_And_Left_And_Right":   "POST_C",
	"Top_And_Right":            "POST_C",

	"Overstruck":        "AFTER_MAIN",
	"Visual_order_left": "PRE_M",
}

var indicOverrides = map[rune]string{
	// These are the variation-selectors. They only appear in the Myanmar grammar
	// but are not Myanmar-specific
	0xFE00: "VS",
	0xFE01: "VS",
	0xFE02: "VS",
	0xFE03: "VS",
	0xFE04: "VS",
	0xFE05: "VS",
	0xFE06: "VS",
	0xFE07: "VS",
	0xFE08: "VS",
	0xFE09: "VS",
	0xFE0A: "VS",
	0xFE0B: "VS",
	0xFE0C: "VS",
	0xFE0D: "VS",
	0xFE0E: "VS",
	0xFE0F: "VS",

	// These appear in the OT Myanmar spec, but are not Myanmar-specific
	0x2015: "PLACEHOLDER",
	0x2022: "PLACEHOLDER",
	0x25FB: "PLACEHOLDER",
	0x25FC: "PLACEHOLDER",
	0x25FD: "PLACEHOLDER",
	0x25FE: "PLACEHOLDER",

	// Indic

	0x0930: "Ra", // Devanagari
	0x09B0: "Ra", // Bengali
	0x09F0: "Ra", // Bengali
	0x0A30: "Ra", // Gurmukhi 	No Reph
	0x0AB0: "Ra", // Gujarati
	0x0B30: "Ra", // Oriya
	0x0BB0: "Ra", // Tamil 	No Reph
	0x0C30: "Ra", // Telugu 	Reph formed only with ZWJ
	0x0CB0: "Ra", // Kannada
	0x0D30: "Ra", // Malayalam 	No Reph, Logical Repha

	// The following act more like the Bindus.
	0x0953: "SM",
	0x0954: "SM",

	// U+0A40 GURMUKHI VOWEL SIGN II may be preceded by U+0A02 GURMUKHI SIGN BINDI.
	0x0A40: "MPst",

	// The following act like consonants.
	0x0A72: "C",
	0x0A73: "C",
	0x1CF5: "C",
	0x1CF6: "C",

	// TODO: The following should only be allowed after a Visarga.
	// For now, just treat them like regular tone marks.
	0x1CE2: "A",
	0x1CE3: "A",
	0x1CE4: "A",
	0x1CE5: "A",
	0x1CE6: "A",
	0x1CE7: "A",
	0x1CE8: "A",

	// TODO: The following should only be allowed after some of
	// the nasalization marks, maybe only for U+1CE9..U+1CF1.
	// For now, just treat them like tone marks.
	0x1CED: "A",

	// The following take marks in standalone clusters, similar to Avagraha.
	0xA8F2: "Symbol",
	0xA8F3: "Symbol",
	0xA8F4: "Symbol",
	0xA8F5: "Symbol",
	0xA8F6: "Symbol",
	0xA8F7: "Symbol",
	0x1CE9: "Symbol",
	0x1CEA: "Symbol",
	0x1CEB: "Symbol",
	0x1CEC: "Symbol",
	0x1CEE: "Symbol",
	0x1CEF: "Symbol",
	0x1CF0: "Symbol",
	0x1CF1: "Symbol",

	0x0A51: "M", // https://github.com/harfbuzz/harfbuzz/issues/524

	// According to ScriptExtensions.txt, these Grantha marks may also be used in Tamil,
	// so the Indic shaper needs to know their categories.
	0x11301: "SM",
	0x11302: "SM",
	0x11303: "SM",
	0x1133B: "N",
	0x1133C: "N",

	0x0AFB: "N", // https://github.com/harfbuzz/harfbuzz/issues/552
	0x0B55: "N", // https://github.com/harfbuzz/harfbuzz/issues/2849

	0x09FC: "PLACEHOLDER", // https://github.com/harfbuzz/harfbuzz/pull/1613
	0x0C80: "PLACEHOLDER", // https://github.com/harfbuzz/harfbuzz/pull/623
	0x0D04: "PLACEHOLDER", // https://github.com/harfbuzz/harfbuzz/pull/3511

	0x25CC: "DOTTEDCIRCLE",

	// Khmer

	0x179A: "Ra",

	0x17CC: "Robatic",
	0x17C9: "Robatic",
	0x17CA: "Robatic",

	0x17C6: "Xgroup",
	0x17CB: "Xgroup",
	0x17CD: "Xgroup",
	0x17CE: "Xgroup",
	0x17CF: "Xgroup",
	0x17D0: "Xgroup",
	0x17D1: "Xgroup",

	0x17C7: "Ygroup",
	0x17C8: "Ygroup",
	0x17DD: "Ygroup",
	0x17D3: "Ygroup", // Just guessing. Uniscribe doesn"t categorize it.

	0x17D9: "PLACEHOLDER", // https://github.com/harfbuzz/harfbuzz/issues/2384

	// Myanmar

	// https://docs.microsoft.com/en-us/typography/script-development/myanmar#analyze

	0x104E: "C", // The spec says C, IndicSyllableCategory says Consonant_Placeholder

	0x1004: "Ra",
	0x101B: "Ra",
	0x105A: "Ra",

	0x1032: "A",
	0x1036: "A",

	0x103A: "As",

	// 0x1040: "D0", // XXX The spec says D0, but Uniscribe doesn"t seem to do.

	0x103E: "MH",
	0x1060: "ML",
	0x103C: "MR",
	0x103D: "MW",
	0x1082: "MW",
	0x103B: "MY",
	0x105E: "MY",
	0x105F: "MY",

	0x1063: "PT",
	0x1064: "PT",
	0x1069: "PT",
	0x106A: "PT",
	0x106B: "PT",
	0x106C: "PT",
	0x106D: "PT",
	0xAA7B: "PT",

	0x1038: "SM",
	0x1087: "SM",
	0x1088: "SM",
	0x1089: "SM",
	0x108A: "SM",
	0x108B: "SM",
	0x108C: "SM",
	0x108D: "SM",
	0x108F: "SM",
	0x109A: "SM",
	0x109B: "SM",
	0x109C: "SM",

	0x104A: "PLACEHOLDER",
}
