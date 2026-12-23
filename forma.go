// Package forma lays out text: it turns a string and styles into lines of
// positioned glyphs that can be drawn, measured and pointed at.
//
// All positions are in pixels, or in whatever unit Style.Size is in. They start
// at the upper left corner of the layout, and y grows downwards. Offsets in the
// text are in bytes.
//
// Vertical text is laid out like horizontal text, and is then turned to the right by
// a quarter as a whole: x goes along the line in any case, and Width is how long
// lines are. Layout.ToPage and Layout.FromPage convert positions.
package forma

import (
	"github.com/timzifer/forma/font"
	"github.com/timzifer/forma/shaping"
)

// A Style says how characters look. The zero value of each field is its default,
// but Font and Size have none.
type Style struct {
	// Font has the glyphs, and Fallback is asked in order for what it lacks.
	Font     *font.Font
	Fallback []*font.Font
	Size     float32 // of an em

	// LetterSpacing is added after each character and WordSpacing after each
	// space. With letters apart there are no ligatures.
	LetterSpacing, WordSpacing float32
	// LineHeight is the height of a line in relation to Size. Zero leaves it to
	// the font.
	LineHeight float32
	// Shift moves the text up from the baseline.
	Shift float32
	// Features are features of the font; Start and End are ignored.
	Features []shaping.Feature
	// Language is a tag as in BCP 47, such as "tr". It can change glyphs.
	Language string

	// Embolden and Slant imitate a style that a family does not have: by how
	// much to thicken outlines, in ems, and how far to lean them, as the tangent
	// of the angle. Nothing in the layout depends on them; the runs pass them on.
	Embolden, Slant float32

	// Orientation says how characters stand in vertical text.
	Orientation Orientation
	// Combine puts the text of a span side by side into the place of one
	// character of vertical text, as is done with short numbers. What is too wide
	// for it is made narrower.
	Combine bool
}

// Orientation says how characters stand in vertical text.
type Orientation uint8

const (
	// Mixed has the characters of Chinese, Japanese and Korean upright, and others
	// turned to the right.
	Mixed Orientation = iota
	// Upright has all characters upright, one below the other.
	Upright
	// Sideways has all characters turned to the right.
	Sideways
)

// A Span gives a part of the text another style than the rest.
type Span struct {
	Start, End int
	Style      Style
}

// Align says where the lines go in the width of a paragraph.
type Align uint8

const (
	Start   Align = iota // left, or right for text from right to left
	End                  // the other side
	Left                 // left in any case
	Right                // right in any case
	Center               // in the middle
	Justify              // on both sides, except for the last line
)

// Direction is the direction of a paragraph.
type Direction uint8

const (
	Auto Direction = iota // that of the first letter
	LTR                   // left to right
	RTL                   // right to left
)

// Writing says how lines go over the page.
type Writing uint8

const (
	// Horizontal lines go to the right, each below the one before.
	Horizontal Writing = iota
	// VerticalRL has lines from top to bottom, each to the left of the one before,
	// as in Chinese and Japanese.
	VerticalRL
	// VerticalLR has lines from top to bottom, each to the right of the one before,
	// as in Mongolian.
	VerticalLR
)

// Wrap says where lines that are too long are broken.
type Wrap uint8

const (
	// Words breaks between words, and within one that is too long for a line.
	Words Wrap = iota
	// WholeWords breaks only between words.
	WholeWords
	// Anywhere breaks between any two characters.
	Anywhere
	// None breaks only after line feeds.
	None
)

// A Paragraph says how text is put into lines. The zero value makes one line of
// each line of the text.
type Paragraph struct {
	// Width is where lines are broken and what they are aligned in. Without it
	// lines are aligned to the longest.
	Width     float32
	Align     Align
	Direction Direction
	Wrap      Wrap
	// Indent moves the first line of a paragraph in, or if it is negative, the
	// others.
	Indent float32
	// Spacing is added between paragraphs, which end with a line feed.
	Spacing float32
	// Tabs are the places that tabs go to, in order. After the last of them they
	// are TabWidth apart, or, if that is zero, eight spaces.
	Tabs     []float32
	TabWidth float32
	// MaxLines is the number of lines to stop after, zero for all of them.
	MaxLines int
	// Ellipsis is put at the end of the last line if text is left out because
	// of MaxLines, and of any line that is too long if Wrap is None.
	Ellipsis string
	// Cell puts every character into a cell of this width, or into two if it is
	// a wide one, as terminals do.
	Cell float32
	// Writing makes the text vertical. See Layout.ToPage for what positions are
	// then.
	Writing Writing
	// FullWidth leaves brackets and full stops of Chinese and Japanese a whole em
	// wide. Otherwise they lose their empty half next to another one, and at the end
	// of a line that they do not fit on, if the font says how.
	FullWidth bool
}

// A Glyph is a glyph and its place in the layout.
type Glyph struct {
	GID font.GID
	// Cluster is the offset in the text of the first character it is for.
	Cluster int32
	// X and Y are where the origin of the glyph is.
	X, Y float32
	// Advance is the width it takes.
	Advance float32
}

// A Run is a piece of a line in one style, font and direction.
type Run struct {
	Font *font.Font
	Size float32
	// Span is the index of the span with the style, -1 for that of the text.
	Span int
	// Start and End are what the run shows of the text.
	Start, End int
	// Level is odd for text from right to left.
	Level uint8
	// X is the left edge, and Baseline where the glyphs stand.
	X, Baseline, Width float32
	Embolden, Slant    float32
	// Upright is set for characters of vertical text that stand upright: their
	// glyphs are turned to the left by a quarter, around the origin, before all of
	// the layout is turned to the right. Baseline is then in the middle of them.
	Upright bool
	// Squeeze is the part of their width that glyphs lose, zero for none. It is
	// not zero only for text with Style.Combine.
	Squeeze float32
	// Glyphs are in order from left to right.
	Glyphs []Glyph
}

// RTL reports whether the text of the run goes from right to left.
func (r *Run) RTL() bool { return r.Level&1 != 0 }

// A Line is a line of the layout.
type Line struct {
	// Start and End are the text of the line, without a line feed. Next is where
	// the next line starts.
	Start, End, Next int
	// X is the left edge of what can be seen, and Width goes to its right edge.
	// Spaces at the end are not counted.
	X, Width float32
	// Baseline is where the glyphs stand, or, in vertical text, the middle of them,
	// unless the style of the text is Sideways. The line goes from Baseline-Ascent to
	// Baseline+Descent.
	Baseline, Ascent, Descent float32
	// RTL is set if the paragraph goes from right to left.
	RTL bool
	// Runs are in order from left to right.
	Runs []Run

	runs, boxes [2]int32
}

// Top returns the upper edge of the line.
func (l *Line) Top() float32 { return l.Baseline - l.Ascent }

// Bottom returns the lower edge of the line.
func (l *Line) Bottom() float32 { return l.Baseline + l.Descent }

// A Rect is a rectangle, with X1 and Y1 the edges on the right and at the
// bottom.
type Rect struct{ X0, Y0, X1, Y1 float32 }

// Metrics is the size of a layout.
type Metrics struct {
	// Width is that of the widest line.
	Width, Height float32
	// Baseline is that of the first line.
	Baseline float32
	Lines    int
	// Truncated is set if text was left out.
	Truncated bool
}
