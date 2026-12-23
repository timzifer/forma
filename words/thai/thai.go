// Package thai has the words of Thai, from ICU. See LICENSE.
package thai

import (
	_ "embed"

	"github.com/timzifer/forma/segment"
)

//go:embed words.bin
var data string

// Dictionary finds the words in Thai text.
var Dictionary = segment.MustDictionary(data)
