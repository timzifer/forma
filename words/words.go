// Package words has the dictionaries for the scripts that are written without
// spaces between words:
//
//	engine := forma.Engine{Dictionaries: words.All()}
//
// They are 1.2 MB in a program. One that needs fewer of the languages takes them
// from the packages below. A program that is passed on needs the notices in the files
// LICENSE there.
package words

import (
	"github.com/timzifer/forma/segment"
	"github.com/timzifer/forma/words/burmese"
	"github.com/timzifer/forma/words/khmer"
	"github.com/timzifer/forma/words/lao"
	"github.com/timzifer/forma/words/thai"
)

// All returns all dictionaries.
func All() []*segment.Dictionary {
	return []*segment.Dictionary{thai.Dictionary, lao.Dictionary, khmer.Dictionary, burmese.Dictionary}
}
