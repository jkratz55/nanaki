package configload

import (
	"reflect"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDecodeDuration(t *testing.T) {
	tests := []struct {
		name string
		in   any
		want any
	}{
		{name: "text", in: "1h30m", want: 90 * time.Minute},
		{name: "already a duration", in: time.Minute, want: time.Minute},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := decodeDuration(reflect.TypeOf(tt.in), durationType, tt.in)
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}

	t.Run("other targets are left alone", func(t *testing.T) {
		got, err := decodeDuration(reflect.TypeFor[int](), reflect.TypeFor[int64](), 30)
		require.NoError(t, err)
		assert.Equal(t, 30, got)
	})
}

func TestIsForeign(t *testing.T) {
	assert.True(t, isForeign(reflect.TypeFor[foreignResources]()))
	assert.False(t, isForeign(reflect.TypeFor[testAuth]()), "a section has koanf tags")
	assert.False(t, isForeign(secretType))
	assert.False(t, isForeign(reflect.TypeFor[string]()))
}
