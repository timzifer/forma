// Package burmese has the words of Burmese, from ICU. See LICENSE.
package burmese

import (
	_ "embed"

	"github.com/timzifer/forma/segment"
)

//go:embed words.bin
var data string

// Dictionary finds the words in Burmese text.
var Dictionary = segment.MustDictionary(data)
