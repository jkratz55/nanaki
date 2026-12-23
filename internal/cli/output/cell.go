package output

import (
	"fmt"
	"strings"
	"unicode"
)

// Tone is what a text means, which becomes a color.
type Tone int

// All tones.
const (
	ToneNone  Tone = iota
	ToneGood       // as it should be
	ToneBusy       // going on
	ToneWarn       // needs a look
	ToneBad        // failed
	ToneMuted      // no longer matters
)

// escapeCodes are the colors of the terminal's own theme.
var escapeCodes = map[Tone]string{
	ToneGood: "\x1b[32m", ToneBusy: "\x1b[36m", ToneWarn: "\x1b[33m", ToneBad: "\x1b[31m", ToneMuted: "\x1b[90m",
}

const reset = "\x1b[0m"

// Cell is a piece of text with a meaning.
type Cell struct {
	Text string
	Tone Tone
}

// Text returns a cell without a particular meaning.
func Text(text string) Cell {
	return Cell{Text: text}
}

// Number returns a cell with a number.
func Number[T ~int | ~int32 | ~int64](number T) Cell {
	return Cell{Text: fmt.Sprint(number)}
}

// OrDash returns a cell with the text, or with a dash if there is none.
func OrDash(text string) Cell {
	if text == "" {
		return Cell{Text: "-"}
	}
	return Cell{Text: text}
}

// Clean makes characters visible that would control a terminal or hide what a text really
// says. Line breaks become spaces.
func Clean(text string) string {
	return clean(text, false)
}

// clean is Clean, which may leave line breaks as they are.
func clean(text string, keepLines bool) string {
	isFine := func(r rune) bool {
		return r == '\t' || keepLines && r == '\n' || !unicode.IsControl(r) && !unicode.Is(unicode.Bidi_Control, r)
	}
	if strings.IndexFunc(text, func(r rune) bool { return !isFine(r) }) < 0 {
		return text
	}
	var cleaned strings.Builder
	for _, r := range text {
		switch {
		case isFine(r):
			cleaned.WriteRune(r)
		case r == '\n':
			cleaned.WriteByte(' ')
		case r == '\r': // The end of a line in the reports of Redis.
		default:
			quoted := fmt.Sprintf("%+q", r)
			cleaned.WriteString(strings.Trim(quoted, "'"))
		}
	}
	return cleaned.String()
}
