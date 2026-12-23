// Package lao has the words of Lao, from ICU. See LICENSE.
package lao

import (
	_ "embed"

	"github.com/timzifer/forma/segment"
)

//go:embed words.bin
var data string

// Dictionary finds the words in Lao text.
var Dictionary = segment.MustDictionary(data)
