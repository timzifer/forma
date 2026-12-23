// Package notosansjp holds Noto Sans JP, for Japanese, a variable font from Thin
// to Black, under the SIL Open Font License.
package notosansjp

import _ "embed"

// TTF is the font, Thin by default.
//
//go:embed notosansjp.ttf
var TTF []byte
