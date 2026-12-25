package redisconn

import (
	"bufio"
	"net"
	"strings"
	"testing"

	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// answer runs a server that gives the same reply to everything but the first commands of a
// client, and returns its address.
func answer(t *testing.T, reply string) (address string) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = listener.Close() })
	go func() {
		for {
			connection, err := listener.Accept()
			if err != nil {
				return
			}
			go func() {
				defer func() { _ = connection.Close() }()
				lines := bufio.NewScanner(connection)
				for lines.Scan() {
					switch strings.ToUpper(lines.Text()) {
					case "HELLO":
						_, _ = connection.Write([]byte("-ERR unknown command\r\n"))
					case "PING":
						_, _ = connection.Write([]byte("+PONG\r\n"))
					case "QUESTION":
						_, _ = connection.Write([]byte(reply))
					}
				}
			}()
		}
	}()
	return listener.Addr().String()
}

// Without the guard, the first of these ends the process, and the others use up its memory.
func TestNewDialer_RefusesExcessiveReplies(t *testing.T) {
	for name, reply := range map[string]string{
		"list":            "*90000000000000\r\n",
		"map":             "%9223372036854775807\r\n",
		"many lists":      strings.Repeat("*100000\r\n", 100),
		"text":            "$400000000\r\n",
		"long text":       "$2000000\r\n" + strings.Repeat("x", 2_000_000),
		"line":            "+" + strings.Repeat("x", 2_000_000) + "\r\n",
		"no number":       "*many\r\n",
		"negative":        "*-5\r\n",
		"behind a text":   "*2\r\n$3\r\nabc\r\n*90000000000000\r\n",
		"behind an error": "*2\r\n-ERR something\r\n*90000000000000\r\n",
	} {
		t.Run(name, func(t *testing.T) {
			client := open(t, Options{Address: answer(t, reply)})
			err := client.Do(t.Context(), "QUESTION").Err()
			require.Error(t, err)
			if name == "no number" || name == "negative" {
				assert.ErrorIs(t, err, ErrUnexpectedReply)
			} else {
				assert.ErrorIs(t, err, ErrOversizedReply)
			}
		})
	}
}

func TestNewDialer_LeavesHonestRepliesAlone(t *testing.T) {
	big := strings.Repeat("*9\r\n$5\r\n", 300_000) // looks like lists, but is a text
	for name, tt := range map[string]struct {
		reply string
		want  any
	}{
		"text":    {"$12\r\n*99999999999\r\n", "*99999999999"},
		"nothing": {"$-1\r\n", nil},
		"list":    {"*4\r\n$2\r\na\n\r\n$0\r\n\r\n:5\r\n*0\r\n", []any{"a\n", "", int64(5), []any{}}},
		"big":     {"$" + "2000000" + "\r\n" + big[:2_000_000] + "\r\n", big[:2_000_000]},
	} {
		t.Run(name, func(t *testing.T) {
			client := open(t, Options{Address: answer(t, tt.reply), MaxReplyBytes: 3 << 20})
			for range 1 + min(1, len(tt.reply)/3_000) { // The limit is for all replies together.
				got, err := client.Do(t.Context(), "QUESTION").Result()
				if tt.want == nil {
					assert.ErrorIs(t, err, redis.Nil)
					continue
				}
				if err != nil {
					assert.ErrorIs(t, err, ErrOversizedReply)
					break
				}
				assert.Equal(t, tt.want, got)
			}
		})
	}
}

// Whatever part of a reply arrives at a time.
func TestReplyGuard_Read_InSmallPieces(t *testing.T) {
	const reply = "*3\r\n$4\r\n*9\r\n\r\n+OK\r\n*90000000000000\r\n"
	server, client := net.Pipe()
	defer func() { _ = client.Close() }()
	go func() {
		defer func() { _ = server.Close() }()
		for i := range len(reply) {
			_, _ = server.Write([]byte{reply[i]})
		}
	}()
	guard := &replyGuard{Conn: client, maxBytes: 100, bytesLeft: 100, elementsLeft: 100, listsLeft: 100}
	read := 0
	buffer := make([]byte, 10)
	var err error
	for err == nil {
		var n int
		n, err = guard.Read(buffer)
		read += n
	}
	require.ErrorIs(t, err, ErrOversizedReply)
	assert.Equal(t, len(reply)-1, read, "everything before the end of the line")
}
