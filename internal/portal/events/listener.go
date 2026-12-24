package events

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"go.uber.org/zap"
)

const (
	// A connection can break without either end noticing, and one that only waits
	// would then wait forever. So it is tested when it has been silent for this long.
	defaultProbeAfter   = 30 * time.Second
	defaultProbeTimeout = 10 * time.Second

	connectTimeout  = 15 * time.Second
	closeTimeout    = 5 * time.Second
	minReconnection = time.Second
	maxReconnection = 30 * time.Second
)

// Connect opens a connection that the Listener then owns.
type Connect func(ctx context.Context) (*pgx.Conn, error)

// Listener receives the messages that the replicas send each other. It keeps one
// connection for this and opens a new one when that breaks.
type Listener struct {
	connect   Connect
	broker    *Broker
	logger    *zap.Logger
	handlers  map[Channel][]func(payload string)
	connected atomic.Bool

	probeAfter   time.Duration
	probeTimeout time.Duration
}

// NewListener returns a Listener that passes events to broker. Run starts it.
func NewListener(connect Connect, broker *Broker, logger *zap.Logger) *Listener {
	return &Listener{
		connect: connect, broker: broker, logger: logger.Named("events.listener"),
		handlers: make(map[Channel][]func(string)), probeAfter: defaultProbeAfter, probeTimeout: defaultProbeTimeout,
	}
}

// Handle registers a function to be called for every message on channel. It is also
// called, with an empty payload, whenever messages may have been missed: it should then
// do what any message could have asked for. It must not block. Handle must not be
// called after Run.
func (l *Listener) Handle(channel Channel, handler func(payload string)) {
	l.handlers[channel] = append(l.handlers[channel], handler)
}

// Connected reports whether messages are being received.
func (l *Listener) Connected() bool {
	return l.connected.Load()
}

// Run receives messages until the context is over.
func (l *Listener) Run(ctx context.Context) {
	pause := minReconnection
	for {
		listened, err := l.listen(ctx)
		if ctx.Err() != nil {
			return
		}
		if listened {
			pause = minReconnection
		}
		l.logger.Warn("not receiving messages from other replicas", zap.Error(err), zap.Duration("retry_in_seconds", pause))
		select {
		case <-ctx.Done():
			return
		case <-time.After(pause):
		}
		pause = min(2*pause, maxReconnection)
	}
}

// listen opens a connection and receives messages until it breaks. It reports whether
// it got as far as receiving.
func (l *Listener) listen(ctx context.Context) (listened bool, err error) {
	conn, err := l.open(ctx)
	if err != nil {
		return false, err
	}
	defer func() {
		closing, cancel := context.WithTimeout(context.WithoutCancel(ctx), closeTimeout)
		defer cancel()
		_ = conn.Close(closing) // Closed either way.
	}()
	l.connected.Store(true)
	defer l.connected.Store(false)
	l.logger.Info("receiving messages from other replicas")

	// Whatever happened before this connection listened has gone unnoticed.
	l.resync()
	for {
		message, err := l.next(ctx, conn)
		if err != nil {
			return true, err
		}
		l.dispatch(Channel(message.Channel), message.Payload)
	}
}

func (l *Listener) open(ctx context.Context) (*pgx.Conn, error) {
	ctx, cancel := context.WithTimeout(ctx, connectTimeout)
	defer cancel()
	conn, err := l.connect(ctx)
	if err != nil {
		return nil, fmt.Errorf("connect: %w", err)
	}
	for _, channel := range channels {
		if _, err := conn.Exec(ctx, "LISTEN "+string(channel)); err != nil {
			_ = conn.Close(ctx) // The first error is the interesting one.
			return nil, fmt.Errorf("listen to %s: %w", channel, err)
		}
	}
	return conn, nil
}

// next waits for a message, and tests the connection while there is none.
func (l *Listener) next(ctx context.Context, conn *pgx.Conn) (*pgconn.Notification, error) {
	for {
		message, err := l.wait(ctx, conn)
		if err == nil {
			return message, nil
		}
		if ctx.Err() != nil || conn.IsClosed() || !errors.Is(err, context.DeadlineExceeded) {
			return nil, err
		}
		if err := l.probe(ctx, conn); err != nil {
			return nil, fmt.Errorf("connection does not answer: %w", err)
		}
	}
}

func (l *Listener) wait(ctx context.Context, conn *pgx.Conn) (*pgconn.Notification, error) {
	ctx, cancel := context.WithTimeout(ctx, l.probeAfter)
	defer cancel()
	return conn.WaitForNotification(ctx)
}

func (l *Listener) probe(ctx context.Context, conn *pgx.Conn) error {
	ctx, cancel := context.WithTimeout(ctx, l.probeTimeout)
	defer cancel()
	return conn.Ping(ctx)
}

func (l *Listener) dispatch(channel Channel, payload string) {
	if channel == ChannelEvents {
		var event Event
		if err := json.Unmarshal([]byte(payload), &event); err != nil {
			l.logger.Warn("unreadable event ignored", zap.Error(err))
			return
		}
		l.broker.Broadcast(event)
	}
	for _, handler := range l.handlers[channel] {
		handler(payload)
	}
}

func (l *Listener) resync() {
	l.broker.Broadcast(Event{Type: Resync})
	for _, handlers := range l.handlers {
		for _, handler := range handlers {
			handler("")
		}
	}
}
