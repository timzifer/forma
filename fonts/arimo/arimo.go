// Package arimo holds Arimo, which has the widths of Arial,
// under the SIL Open Font License.
package arimo

import _ "embed"

// TTF is the regular font.
//
//go:embed arimo.ttf
var TTF []byte

// Bold is the bold font.
//
//go:embed arimo-bold.ttf
var Bold []byte

// Italic is the italic font.
//
//go:embed arimo-italic.ttf
var Italic []byte

// BoldItalic is the bold italic font.
//
//go:embed arimo-bolditalic.ttf
var BoldItalic []byte
