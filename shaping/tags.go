package shaping

import (
	"strconv"
	"strings"
)

// scriptTags returns what OpenType calls a script, the best first. A language
// can ask for one with a private subtag, as in x-hbscdev2.
func scriptTags(script uint32, lang string) []uint32 {
	if t, ok := privateTag(lang, "-hbsc", strings.ToLower); ok {
		return []uint32{t}
	}
	s := unpack(script)
	var tags []uint32
	n := ""
	switch s {
	case "Beng":
		n = "bng"
	case "Deva":
		n = "dev"
	case "Gujr":
		n = "gjr"
	case "Guru":
		n = "gur"
	case "Knda":
		n = "knd"
	case "Mlym":
		n = "mlm"
	case "Orya":
		n = "ory"
	case "Taml":
		n = "tml"
	case "Telu":
		n = "tel"
	case "Mymr":
		tags = append(tags, tag("mym2"))
	case "Zmth":
		return []uint32{tag("math")}
	case "Hira":
		return []uint32{tag("kana")}
	case "Laoo":
		return []uint32{tag("lao ")}
	case "Yiii":
		return []uint32{tag("yi  ")}
	case "Nkoo":
		return []uint32{tag("nko ")}
	case "Vaii":
		return []uint32{tag("vai ")}
	}
	if n != "" {
		tags = append(tags, tag(n+"3"), tag(n+"2"))
	}
	if script != 0 {
		tags = append(tags, script|0x20000000)
	}
	return tags
}

// languageTags returns what OpenType calls a language.
func languageTags(lang string) []uint32 {
	if lang == "" {
		return nil
	}
	if t, ok := privateTag(lang, "-hbot", strings.ToUpper); ok {
		return []uint32{t}
	}
	lang = strings.ToLower(strings.ReplaceAll(lang, "_", "-"))
	if i := strings.Index(lang, "-x-"); i >= 0 {
		lang = lang[:i]
	}
	first, rest, _ := strings.Cut(lang, "-")
	parts := strings.Split(rest, "-")
	has := func(s string) bool {
		for _, p := range parts {
			if p == s {
				return true
			}
		}
		return false
	}
	for _, v := range [...][2]string{{"fonnapa", "APPH"}, {"fonipa", "IPPH"}, {"geok", "KGE "},
		{"syre", "SYRE"}, {"syrj", "SYRJ"}, {"syrn", "SYRN"}} {
		if has(v[0]) {
			return []uint32{tag(v[1])}
		}
	}
	switch {
	case lang == "art-lojban":
		return []uint32{tag("JBO ")}
	case lang == "i-navajo":
		return []uint32{tag("NAV "), tag("ATH ")}
	case lang == "i-lux":
		return []uint32{tag("LTZ ")}
	case lang == "i-hak" || lang == "zh-min" || lang == "zh-min-nan":
		return []uint32{tag("ZHS ")}
	case lang == "no-bok":
		return []uint32{tag("NOR ")}
	case lang == "no-nyn":
		return []uint32{tag("NYN "), tag("NOR ")}
	case first == "ga" && parts[0] == "latg":
		return []uint32{tag("IRT ")}
	case first == "el" && has("polyton"):
		return []uint32{tag("PGR ")}
	case first == "hy" && has("arevmda"):
		return []uint32{tag("HYE ")}
	case first == "mnw" && has("th"):
		return []uint32{tag("MONT")}
	case first == "oc" && has("provenc"):
		return []uint32{tag("PRO ")}
	case first == "ro" && has("md"):
		return []uint32{tag("MOL ")}
	}
	tags := languagesOf(first)
	if len(tags) == 1 && tags[0] == tag("ZHS ") {
		// How Chinese is written matters more than how it is spoken.
		switch hant := parts[0] == "hant"; {
		case parts[0] == "hans":
		case hant && len(parts) > 1 && parts[1] == "hk", !hant && has("hk"):
			return []uint32{tag("ZHH ")}
		case hant && len(parts) > 1 && parts[1] == "mo", !hant && has("mo"):
			return []uint32{tag("ZHTM"), tag("ZHH ")}
		case hant, has("tw"):
			return []uint32{tag("ZHT ")}
		}
	}
	if len(lang) >= 6 && len(parts[0]) == 3 && 'a' <= parts[0][0] && parts[0][0] <= 'z' {
		// zh-yue is as good as yue.
		first = parts[0]
		tags = languagesOf(first)
	}
	if tags == nil && len(first) == 3 && !strings.Contains(languages, " "+first+" ") {
		tags = []uint32{tag(strings.ToUpper(first) + " ")}
	}
	return tags
}

func languagesOf(lang string) []uint32 {
	i := strings.Index(languages, " "+lang+":")
	if i < 0 {
		return nil
	}
	s, _, _ := strings.Cut(languages[i+len(lang)+2:], " ")
	var tags []uint32
	for t := range strings.SplitSeq(s, ":") {
		tags = append(tags, uint32(MakeTag(t)))
	}
	return tags
}

func privateTag(lang, prefix string, change func(string) string) (uint32, bool) {
	i := strings.Index(lang, "x-")
	if i < 0 || i > 0 && lang[i-1] != '-' {
		return 0, false
	}
	_, s, ok := strings.Cut(strings.ToLower(lang[i+1:]), prefix)
	if !ok {
		return 0, false
	}
	if strings.HasPrefix(s, "-") {
		if len(s) < 9 {
			return 0, false
		}
		v, err := strconv.ParseUint(s[1:9], 16, 32)
		return uint32(v), err == nil
	}
	n := 0
	for n < 4 && n < len(s) && s[n] != '-' {
		n++
	}
	if n == 0 {
		return 0, false
	}
	t := uint32(MakeTag(change(s[:n])))
	if t&0xDFDFDFDF == tag("DFLT") {
		t ^= 0x20202020
	}
	return t, true
}
