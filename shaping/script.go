package shaping

import "github.com/timzifer/forma/internal/ucd"

var latin = MakeTag("Latn")

// ScriptOf returns the script of the first character of s that has one, for
// Input.Script, or zero.
func ScriptOf(s string) Tag {
	for _, r := range s {
		if r < 0x80 { // Latin letters, and characters of no script
			if c := r | 0x20; c >= 'a' && c <= 'z' {
				return latin
			}
			continue
		}
		if s := ucd.Lookup(r).Script; s != ucd.Common && s != ucd.Inherited && s != ucd.Unknown {
			return MakeTag(s.Tag())
		}
	}
	return 0
}
