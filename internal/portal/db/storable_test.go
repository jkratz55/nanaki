package db

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestStorableText(t *testing.T) {
	assert.Equal(t, "plain ü", StorableText("plain ü"))
	assert.Equal(t, "a\ufffdb\ufffd", StorableText("a\x00b\xff"))
}

func TestStorableJSON(t *testing.T) {
	assert.Equal(t, `{"text":"a\ufffdb"}`, string(StorableJSON([]byte(`{"text":"a\u0000b"}`))))
}
