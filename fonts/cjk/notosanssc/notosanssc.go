// Package notosanssc holds Noto Sans SC, for simplified Chinese, a variable font from Thin
// to Black, under the SIL Open Font License.
package notosanssc

import _ "embed"

// TTF is the font, Thin by default.
//
//go:embed notosanssc.ttf
var TTF []byte
