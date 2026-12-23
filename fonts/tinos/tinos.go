// Package tinos holds Tinos, which has the widths of Times New Roman,
// under the SIL Open Font License.
package tinos

import _ "embed"

// TTF is the regular font.
//
//go:embed tinos.ttf
var TTF []byte

// Bold is the bold font.
//
//go:embed tinos-bold.ttf
var Bold []byte

// Italic is the italic font.
//
//go:embed tinos-italic.ttf
var Italic []byte

// BoldItalic is the bold italic font.
//
//go:embed tinos-bolditalic.ttf
var BoldItalic []byte
