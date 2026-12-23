// Package notosanskr holds Noto Sans KR, for Korean, a variable font from Thin
// to Black, under the SIL Open Font License.
package notosanskr

import _ "embed"

// TTF is the font, Thin by default.
//
//go:embed notosanskr.ttf
var TTF []byte
