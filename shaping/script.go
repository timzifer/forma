package shaping

import "github.com/timzifer/forma/internal/ucd"

// ScriptOf returns the script of the first character of s that has one, for
// Input.Script, or zero.
func ScriptOf(s string) Tag {
	for _, r := range s {
		if s := ucd.Lookup(r).Script; s != ucd.Common && s != ucd.Inherited && s != ucd.Unknown {
			return MakeTag(s.Tag())
		}
	}
	return 0
}
