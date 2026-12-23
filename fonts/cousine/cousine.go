// Package cousine holds Cousine, which has the widths of Courier New,
// under the SIL Open Font License.
package cousine

import _ "embed"

// TTF is the regular font.
//
//go:embed cousine.ttf
var TTF []byte

// Bold is the bold font.
//
//go:embed cousine-bold.ttf
var Bold []byte

// Italic is the italic font.
//
//go:embed cousine-italic.ttf
var Italic []byte

// BoldItalic is the bold italic font.
//
//go:embed cousine-bolditalic.ttf
var BoldItalic []byte
