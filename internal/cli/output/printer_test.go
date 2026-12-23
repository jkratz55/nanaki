package output

import (
	"bytes"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestPrinter_Table(t *testing.T) {
	columns := []Column{{Header: "NAME"}, {Header: "COUNT", IsNumber: true}, {Header: "STATUS"}}
	rows := [][]Cell{{Text("Zürich"), Number(5), {Text: "ready", Tone: ToneGood}}, {Text("a\x1b[31m"), Number(12), {Text: "failed", Tone: ToneBad}}}
	var out bytes.Buffer
	NewPrinter(&out, false).Table(columns, rows)
	assert.Equal(t, "NAME       COUNT  STATUS\nZürich         5  ready\na\\x1b[31m     12  failed\n", out.String())

	out.Reset()
	NewPrinter(&out, true).Table(columns, rows)
	assert.Equal(t, "NAME       COUNT  STATUS\nZürich         5  \x1b[32mready\x1b[0m\na\\x1b[31m     12  \x1b[31mfailed\x1b[0m\n", out.String())
}

type brokenWriter struct{}

func (brokenWriter) Write([]byte) (int, error) { return 0, errors.New("disk full") }

func TestPrinter_Err(t *testing.T) {
	printer := NewPrinter(brokenWriter{}, false)
	printer.Line("one")
	printer.Line("two")
	assert.EqualError(t, printer.Err(), "disk full")
}

func TestPrinter_Document_RefusesNonsense(t *testing.T) {
	for _, format := range []Format{FormatJSON, FormatYAML} {
		var out bytes.Buffer
		printer := NewPrinter(&out, false)
		printer.Document(format, []byte("{"))
		assert.Error(t, printer.Err())
		assert.Empty(t, out.String())
	}
}

func TestPrinter_Block(t *testing.T) {
	var out bytes.Buffer
	NewPrinter(&out, false).Block("one\r\n\ttwo\x07\n\n")
	assert.Equal(t, "one\n\ttwo\\a\n", out.String())
}
