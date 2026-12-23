package cli

import (
	"context"
	"io"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestLineReader_Line(t *testing.T) {
	reader := newLineReader(strings.NewReader("one\r\ntwo"))
	for _, expected := range []string{"one", "two"} {
		line, err := reader.line(t.Context())
		assert.NoError(t, err)
		assert.Equal(t, expected, line)
	}
	_, err := reader.line(t.Context())
	assert.ErrorIs(t, err, io.EOF)
}

func TestLineReader_Line_GivesUpWhenInterrupted(t *testing.T) {
	silent, writer := io.Pipe() // Nobody types anything.
	defer func() { _ = writer.Close() }()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := newLineReader(silent).line(ctx)
	assert.ErrorIs(t, err, context.Canceled)
}
