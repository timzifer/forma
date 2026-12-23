// Package notoemoji holds Noto Emoji, in one colour, a variable font
// under the SIL Open Font License.
package notoemoji

import _ "embed"

// TTF is the font.
//
//go:embed notoemoji.ttf
var TTF []byte
