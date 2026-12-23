package output

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestClean(t *testing.T) {
	for text, expected := range map[string]string{
		"plain, with ümlauts 日本": "plain, with ümlauts 日本",
		"two\r\nlines":           "two lines",
		"a\tb":                   "a\tb",
		"\x1b]0;title\x07":       `\x1b]0;title\a`,
		"\u009b31m":              `\u009b31m`,
		"abc\u202ecba":           `abc\u202ecba`,
	} {
		assert.Equal(t, expected, Clean(text))
	}
}
