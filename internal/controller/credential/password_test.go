package credential

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGeneratePassword_HasTheRequestedLength(t *testing.T) {
	for _, length := range []int{24, defaultPasswordLength, 128} {
		password, err := generatePassword(length)
		require.NoError(t, err)
		assert.Len(t, password.Reveal(), length)
	}
}

func TestGeneratePassword_NeverRepeats(t *testing.T) {
	first, err := generatePassword(defaultPasswordLength)
	require.NoError(t, err)
	second, err := generatePassword(defaultPasswordLength)
	require.NoError(t, err)
	assert.False(t, first.Equal(second))
}

// Taking a random byte modulo 62 would make the first eight letters a quarter
// more likely than the rest.
func TestGeneratePassword_UsesEveryCharacterEquallyOften(t *testing.T) {
	const perCharacter = 2000
	password, err := generatePassword(perCharacter * len(passwordAlphabet))
	require.NoError(t, err)
	for _, character := range passwordAlphabet {
		count := strings.Count(password.Reveal(), string(character))
		// Seven standard deviations: chance alone practically never gets there.
		assert.InDelta(t, perCharacter, count, 313, string(character))
	}
}
