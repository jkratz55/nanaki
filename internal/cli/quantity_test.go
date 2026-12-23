package cli

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestParseMemory(t *testing.T) {
	for text, expected := range map[string]int{"4Gi": 4096, "512Mi": 512, "1.5Gi": 1536, "0.25Gi": 256} {
		mib, err := parseMemory(text)
		assert.NoError(t, err, text)
		assert.Equal(t, expected, mib, text)
	}
	for _, text := range []string{"", "4", "4G", "Gi", "-4Gi", "0Gi", "1.5Mi", "1e3Mi", "0x4Mi", "infGi", "4 Gi", "99999999999Gi", "1.2.3Gi"} {
		_, err := parseMemory(text)
		assert.ErrorContains(t, err, "--memory: ", text)
	}
}

func TestParseStorage(t *testing.T) {
	gib, err := parseStorage("tiering-storage", "64Gi")
	assert.NoError(t, err)
	assert.Equal(t, 64, gib)
	for _, text := range []string{"64", "512Mi", "1.5Gi"} {
		_, err := parseStorage("tiering-storage", text)
		assert.Error(t, err, text)
	}
}

func TestParseSettings(t *testing.T) {
	settings, err := parseSettings([]string{"a=b=c", "empty="})
	assert.NoError(t, err)
	assert.Equal(t, map[string]string{"a": "b=c", "empty": ""}, settings)
}
