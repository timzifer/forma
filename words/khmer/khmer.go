// Package khmer has the words of Khmer, from ICU. See LICENSE.
package khmer

import (
	_ "embed"

	"github.com/timzifer/forma/segment"
)

//go:embed words.bin
var data string

// Dictionary finds the words in Khmer text.
var Dictionary = segment.MustDictionary(data)
