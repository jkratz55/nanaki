package redisconn

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"strconv"
	"time"
)

const (
	defaultReplyBytes = 1 << 20
	// The longest honest replies are a slow log and the configuration.
	maxReplyElements = 1 << 17
	maxReplyLists    = 1 << 14
	// headerLength is more than the first line of a list or a text can need.
	headerLength = 32
)

// ErrOversizedReply means that a server sends more than an honest one would.
var ErrOversizedReply = errors.New("the server's replies are too large")

// NewDialer returns a function that connects like the client library does by default, but gives up
// when the replies become too large. maxBytes is the limit for all replies on a connection
// together; 0 stands for 1 MiB.
//
// The Agent connects to whatever looks like Redis, and in many clusters anybody can make a pod
// look like that. The library allocates what a reply announces before any of it has arrived: a
// list of 10^14 elements makes it panic, and a smaller one uses up the memory of the process.
func NewDialer(timeout time.Duration, maxBytes int64) func(ctx context.Context, network, address string) (net.Conn, error) {
	if maxBytes == 0 {
		maxBytes = defaultReplyBytes
	}
	dialer := net.Dialer{Timeout: timeout}
	return func(ctx context.Context, network, address string) (net.Conn, error) {
		connection, err := dialer.DialContext(ctx, network, address)
		if err != nil {
			return nil, err
		}
		return &replyGuard{
			Conn: connection, maxBytes: maxBytes, bytesLeft: maxBytes, elementsLeft: maxReplyElements, listsLeft: maxReplyLists,
		}, nil
	}
}

// replyGuard reads along with the client, just enough to see what the replies announce.
type replyGuard struct {
	net.Conn

	maxBytes, bytesLeft     int64
	elementsLeft, listsLeft int64
	line                    []byte // the beginning of the present line
	skip                    int64  // how much of a text is still to come
}

// Read implements net.Conn.
func (g *replyGuard) Read(buffer []byte) (int, error) {
	n, err := g.Conn.Read(buffer)
	if problem := g.inspect(buffer[:n]); problem != nil {
		return 0, problem
	}
	return n, err //nolint:wrapcheck // The library looks at it.
}

func (g *replyGuard) inspect(received []byte) error {
	if g.bytesLeft -= int64(len(received)); g.bytesLeft < 0 {
		return ErrOversizedReply
	}
	for len(received) > 0 {
		if g.skip > 0 {
			skipped := min(g.skip, int64(len(received)))
			g.skip, received = g.skip-skipped, received[skipped:]
			continue
		}
		line, rest, isComplete := bytes.Cut(received, []byte("\n"))
		if missing := headerLength - len(g.line); missing > 0 {
			g.line = append(g.line, line[:min(missing, len(line))]...)
		}
		if !isComplete {
			return nil
		}
		received = rest
		if err := g.inspectLine(bytes.TrimSuffix(g.line, []byte("\r"))); err != nil {
			return err
		}
		g.line = g.line[:0]
	}
	return nil
}

func (g *replyGuard) inspectLine(line []byte) error {
	if len(line) == 0 || !bytes.ContainsRune([]byte("*%~>|$=!"), rune(line[0])) {
		return nil // The reply is in the line itself.
	}
	length, err := strconv.ParseInt(string(line[1:]), 10, 64)
	if err != nil || length < -1 { // -1 stands for nothing at all.
		return fmt.Errorf("%w: %q is no length", ErrUnexpectedReply, line)
	}
	length = max(0, length)
	switch line[0] {
	case '$', '=', '!':
		if length > g.maxBytes {
			return ErrOversizedReply
		}
		g.skip = length // The end of the line that follows is read like an empty line.
		return nil
	case '%', '|':
		length = min(length, maxReplyElements) * 2 // a key and a value
	}
	g.listsLeft--
	if length > g.elementsLeft || g.listsLeft < 0 {
		return ErrOversizedReply
	}
	g.elementsLeft -= length
	return nil
}
