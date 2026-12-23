package output

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"

	"sigs.k8s.io/yaml"
)

const gap = "  " // between two columns

// Column is one column of a table.
type Column struct {
	Header   string
	IsNumber bool // aligned to the right
}

// Columns returns columns of text with these headers.
func Columns(headers ...string) []Column {
	columns := make([]Column, len(headers))
	for i, header := range headers {
		columns[i].Header = header
	}
	return columns
}

// Field is one line of a description.
type Field struct {
	Label string
	Value Cell
}

// Printer writes to one place. The first error is kept and makes everything after it do
// nothing, so that callers need to ask only once.
type Printer struct {
	out      io.Writer
	hasColor bool
	err      error
}

// NewPrinter returns a printer that writes to out.
func NewPrinter(out io.Writer, hasColor bool) *Printer {
	return &Printer{out: out, hasColor: hasColor}
}

// Err returns the first error.
func (p *Printer) Err() error {
	return p.err
}

// Document writes an answer of the Portal unchanged, apart from its layout.
func (p *Printer) Document(format Format, content json.RawMessage) {
	if format == FormatYAML {
		written, err := yaml.JSONToYAML(content)
		if err != nil {
			p.fail(fmt.Errorf("write YAML: %w", err))
			return
		}
		p.write(string(written))
		return
	}
	var written bytes.Buffer
	if err := json.Indent(&written, content, "", "  "); err != nil {
		p.fail(fmt.Errorf("write JSON: %w", err))
		return
	}
	p.write(written.String() + "\n")
}

// Line writes a line of text.
func (p *Printer) Line(text string) {
	p.write(Clean(text) + "\n")
}

// Block writes a text that has several lines.
func (p *Printer) Block(text string) {
	p.write(strings.TrimRight(clean(text, true), "\n") + "\n")
}

// Title begins a new section.
func (p *Printer) Title(text string) {
	p.write("\n" + Clean(text) + "\n")
}

// Fields writes a description, with the values below each other.
func (p *Printer) Fields(fields []Field) {
	width := 0
	for _, field := range fields {
		width = max(width, utf8.RuneCountInString(field.Label)+1)
	}
	for _, field := range fields {
		p.write(strings.TrimRight(pad(field.Label+":", width, false)+gap+p.color(Clean(field.Value.Text), field.Value.Tone), " ") + "\n")
	}
}

// Table writes rows with aligned columns.
func (p *Printer) Table(columns []Column, rows [][]Cell) {
	widths := make([]int, len(columns))
	headers := make([]Cell, len(columns))
	for i, column := range columns {
		headers[i] = Text(column.Header)
	}
	for _, row := range append([][]Cell{headers}, rows...) {
		for i, cell := range row {
			widths[i] = max(widths[i], utf8.RuneCountInString(Clean(cell.Text)))
		}
	}
	p.row(columns, widths, headers)
	for _, row := range rows {
		p.row(columns, widths, row)
	}
}

func (p *Printer) row(columns []Column, widths []int, row []Cell) {
	parts := make([]string, len(row))
	for i, cell := range row {
		text := Clean(cell.Text)
		// Without spaces at the end of the line.
		if width := widths[i]; i < len(row)-1 || columns[i].IsNumber {
			text = pad(text, width, columns[i].IsNumber)
		}
		parts[i] = p.color(text, cell.Tone)
	}
	p.write(strings.TrimRight(strings.Join(parts, gap), " ") + "\n")
}

func (p *Printer) color(text string, tone Tone) string {
	if !p.hasColor || tone == ToneNone {
		return text
	}
	return escapeCodes[tone] + text + reset
}

func (p *Printer) write(text string) {
	if p.err == nil {
		_, err := io.WriteString(p.out, text)
		p.fail(err)
	}
}

func (p *Printer) fail(err error) {
	if p.err == nil {
		p.err = err
	}
}

// pad fills a text up with spaces.
func pad(text string, width int, isRight bool) string {
	spaces := strings.Repeat(" ", max(0, width-utf8.RuneCountInString(text)))
	if isRight {
		return spaces + text
	}
	return text + spaces
}
