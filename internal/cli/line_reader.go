package cli

import (
	"bufio"
	"context"
	"errors"
	"io"
	"strings"
)

// lineReader reads what a user types, but gives up when the command is interrupted.
type lineReader struct {
	in *bufio.Reader
}

func newLineReader(in io.Reader) *lineReader {
	return &lineReader{in: bufio.NewReader(in)}
}

// line returns the next line. Reading cannot be stopped, so an interrupted read goes on in
// the background until the process ends.
func (r *lineReader) line(ctx context.Context) (string, error) {
	type result struct {
		text string
		err  error
	}
	results := make(chan result, 1)
	go func() {
		text, err := r.in.ReadString('\n')
		if errors.Is(err, io.EOF) && text != "" { // The last line need not end.
			err = nil
		}
		results <- result{strings.TrimRight(text, "\r\n"), err}
	}()
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case read := <-results:
		return read.text, read.err
	}
}
