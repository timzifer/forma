// Package goregular holds the font Go, by Bigelow & Holmes for the Go project,
// under the BSD license.
package goregular

import _ "embed"

// TTF is the regular font.
//
//go:embed goregular.ttf
var TTF []byte

// Bold is the bold font.
//
//go:embed goregular-bold.ttf
var Bold []byte

// Italic is the italic font.
//
//go:embed goregular-italic.ttf
var Italic []byte

// BoldItalic is the bold italic font.
//
//go:embed goregular-bolditalic.ttf
var BoldItalic []byte
