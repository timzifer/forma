package system

// generic are the families that stand for a kind of font, those first that only
// one platform has.
var generic = map[string][]string{
	SansSerif: {"Segoe UI", "Helvetica Neue", "Noto Sans", "Roboto", "DejaVu Sans", "Liberation Sans", "Arimo", "Cantarell",
		"Ubuntu", "Open Sans", "Arial", "Helvetica", "Nimbus Sans", "FreeSans"},
	Serif: {"Cambria", "Times New Roman", "Times", "Noto Serif", "DejaVu Serif", "Liberation Serif", "Tinos", "Georgia",
		"Nimbus Roman", "FreeSerif"},
	Monospace: {"Cascadia Mono", "Consolas", "Menlo", "Noto Sans Mono", "DejaVu Sans Mono", "Liberation Mono", "Cousine",
		"Droid Sans Mono", "Ubuntu Mono", "Courier New", "Nimbus Mono PS", "FreeMono"},
	Emoji: {"Segoe UI Emoji", "Apple Color Emoji", "Noto Color Emoji", "Noto Emoji", "Twemoji", "Twitter Color Emoji"},
}

// scripts are the families for a script by its ISO 15924 code, and for Han by
// language: of Windows, macOS, and Linux and Android.
var scripts = map[string][]string{
	"ja": {"Yu Gothic UI", "Yu Gothic", "Meiryo", "MS Gothic", "Hiragino Sans", "Hiragino Kaku Gothic ProN", "Noto Sans CJK JP",
		"Noto Sans JP", "Source Han Sans JP", "IPAexGothic", "IPAGothic", "TakaoPGothic", "VL PGothic"},
	"ko": {"Malgun Gothic", "Gulim", "Apple SD Gothic Neo", "Noto Sans CJK KR", "Noto Sans KR", "Source Han Sans KR",
		"NanumGothic", "UnDotum", "Baekmuk Dotum"},
	"zh-Hans": {"Microsoft YaHei UI", "Microsoft YaHei", "SimSun", "PingFang SC", "Hiragino Sans GB", "Heiti SC", "Noto Sans CJK SC",
		"Noto Sans SC", "Source Han Sans SC", "WenQuanYi Micro Hei", "WenQuanYi Zen Hei", "Droid Sans Fallback"},
	"zh-Hant": {"Microsoft JhengHei UI", "Microsoft JhengHei", "PMingLiU", "PingFang TC", "Heiti TC", "Noto Sans CJK TC",
		"Noto Sans TC", "Source Han Sans TC", "AR PL UMing TW"},
	"zh-HK": {"Microsoft JhengHei UI", "Microsoft JhengHei", "PingFang HK", "Noto Sans CJK HK", "Noto Sans HK", "Source Han Sans HK",
		"PingFang TC", "Noto Sans CJK TC", "Noto Sans TC"},

	"Arab": {"Segoe UI", "Geeza Pro", "Noto Sans Arabic", "Noto Naskh Arabic", "Arial", "DejaVu Sans"},
	"Armn": {"Segoe UI", "Mshtakan", "Noto Sans Armenian"},
	"Beng": {"Nirmala UI", "Kohinoor Bangla", "Bangla Sangam MN", "Noto Sans Bengali", "Lohit Bengali"},
	"Cans": {"Gadugi", "Euphemia UCAS", "Noto Sans Canadian Aboriginal"},
	"Cher": {"Gadugi", "Plantagenet Cherokee", "Galvji", "Noto Sans Cherokee"},
	"Deva": {"Nirmala UI", "Kohinoor Devanagari", "Devanagari Sangam MN", "Noto Sans Devanagari", "Lohit Devanagari"},
	"Ethi": {"Ebrima", "Kefa", "Noto Sans Ethiopic"},
	"Geor": {"Segoe UI", "Helvetica Neue", "Noto Sans Georgian"},
	"Gujr": {"Nirmala UI", "Kohinoor Gujarati", "Gujarati Sangam MN", "Noto Sans Gujarati", "Lohit Gujarati"},
	"Guru": {"Nirmala UI", "Mukta Mahee", "Gurmukhi MN", "Noto Sans Gurmukhi", "Lohit Gurmukhi"},
	"Hebr": {"Segoe UI", "Arial Hebrew", "Noto Sans Hebrew", "Arial"},
	"Java": {"Javanese Text", "Noto Sans Javanese"},
	"Khmr": {"Leelawadee UI", "Khmer Sangam MN", "Noto Sans Khmer"},
	"Knda": {"Nirmala UI", "Noto Sans Kannada", "Kannada Sangam MN", "Lohit Kannada"},
	"Laoo": {"Leelawadee UI", "Lao Sangam MN", "Noto Sans Lao Looped", "Noto Sans Lao"},
	"Mlym": {"Nirmala UI", "Malayalam Sangam MN", "Noto Sans Malayalam", "Lohit Malayalam"},
	"Mong": {"Mongolian Baiti", "Noto Sans Mongolian"},
	"Mymr": {"Myanmar Text", "Noto Sans Myanmar", "Myanmar Sangam MN"},
	"Nkoo": {"Ebrima", "Noto Sans NKo"},
	"Olck": {"Nirmala UI", "Noto Sans Ol Chiki"},
	"Orya": {"Nirmala UI", "Noto Sans Oriya", "Oriya Sangam MN", "Lohit Odia"},
	"Sinh": {"Nirmala UI", "Sinhala Sangam MN", "Noto Sans Sinhala"},
	"Syrc": {"Segoe UI Historic", "Estrangelo Edessa", "Noto Sans Syriac"},
	"Taml": {"Nirmala UI", "Tamil Sangam MN", "Noto Sans Tamil", "Lohit Tamil"},
	"Telu": {"Nirmala UI", "Kohinoor Telugu", "Telugu Sangam MN", "Noto Sans Telugu", "Lohit Telugu"},
	"Tfng": {"Ebrima", "Noto Sans Tifinagh"},
	"Thaa": {"MV Boli", "Noto Sans Thaana"},
	"Thai": {"Leelawadee UI", "Thonburi", "Noto Sans Thai Looped", "Noto Sans Thai", "Loma", "Garuda"},
	"Tibt": {"Microsoft Himalaya", "Kailasa", "Noto Sans Tibetan", "Noto Serif Tibetan"},
	"Vaii": {"Ebrima", "Noto Sans Vai"},
	"Yiii": {"Microsoft Yi Baiti", "Noto Sans Yi"},

	// Symbols, and what several scripts use.
	"Zyyy": {"Segoe UI Symbol", "Apple Symbols", "Noto Sans Symbols", "Noto Sans Symbols 2", "Noto Sans Symbols2", "Cambria Math",
		"STIX Two Math", "Noto Sans Math", "DejaVu Sans", "Symbola"},
	"Brai": {"Segoe UI Symbol", "Apple Braille", "Noto Sans Symbols 2", "Noto Sans Symbols2", "DejaVu Sans"},
}

// serifs come before the scripts for text in a serif.
var serifs = map[string][]string{
	"ja":      {"Yu Mincho", "MS Mincho", "Hiragino Mincho ProN", "Noto Serif CJK JP", "Noto Serif JP", "Source Han Serif JP", "IPAexMincho"},
	"ko":      {"Batang", "AppleMyungjo", "Noto Serif CJK KR", "Noto Serif KR", "Source Han Serif KR", "NanumMyeongjo"},
	"zh-Hans": {"SimSun", "Songti SC", "Noto Serif CJK SC", "Noto Serif SC", "Source Han Serif SC", "AR PL UMing CN"},
	"zh-Hant": {"PMingLiU", "Songti TC", "Noto Serif CJK TC", "Noto Serif TC", "Source Han Serif TC", "AR PL UMing TW"},
	"zh-HK":   {"MingLiU_HKSCS", "Songti TC", "Noto Serif CJK HK", "Noto Serif HK", "AR PL UMing HK"},
	"Arab":    {"Times New Roman", "Noto Naskh Arabic"},
	"Armn":    {"Sylfaen", "Noto Serif Armenian"},
	"Beng":    {"Noto Serif Bengali"},
	"Deva":    {"Noto Serif Devanagari"},
	"Ethi":    {"Noto Serif Ethiopic"},
	"Geor":    {"Sylfaen", "Noto Serif Georgian"},
	"Hebr":    {"Times New Roman", "New Peninim MT", "Noto Serif Hebrew"},
	"Khmr":    {"Noto Serif Khmer"},
	"Laoo":    {"Noto Serif Lao"},
	"Mymr":    {"Noto Serif Myanmar"},
	"Sinh":    {"Noto Serif Sinhala"},
	"Taml":    {"Noto Serif Tamil"},
	"Thai":    {"Noto Serif Thai"},
	"Tibt":    {"Noto Serif Tibetan"},
}
