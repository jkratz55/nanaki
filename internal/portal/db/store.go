package db

import (
	"context"
	"errors"
	"fmt"
	"net"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.opentelemetry.io/otel/trace"

	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
	"github.com/jkratz55/nanaki/internal/secret"
)

const (
	// openTimeout limits how long Open waits for the first connection.
	openTimeout = 15 * time.Second
	// connectTimeout limits how long opening a connection takes, unless the URL says something
	// else. The pool goes on with that after whoever wanted the connection has given up. If the
	// host of the database is gone, all places in the pool would soon be taken by attempts that
	// wait for an answer, also long after the database is back.
	connectTimeout = 10 * time.Second
	// pingTimeout is how long a connection may take to show that it still works, or to accept
	// serverSettings.
	pingTimeout = 5 * time.Second
)

// keepalive finds out within half a minute that the host at the other end is gone. The
// default of the operating system is hours.
var keepalive = net.KeepAliveConfig{Enable: true, Idle: 15 * time.Second, Interval: 5 * time.Second, Count: 3}

// serverSettings make PostgreSQL do the same at its end. The locks of a Portal whose node has
// disappeared would otherwise keep all others waiting. They are set once connected, because a
// pooler refuses parameters that it does not know. Without TCP they have no effect.
const serverSettings = `SELECT set_config('tcp_keepalives_idle', '15', false), set_config('tcp_keepalives_interval', '5', false),
	set_config('tcp_keepalives_count', '3', false), set_config('tcp_user_timeout', '30000', false),
	set_config('idle_in_transaction_session_timeout', '120000', false)`

// Options says how to connect.
type Options struct {
	URL      secret.Value
	MaxConns int32
	// ApplicationName is how the connections are called in pg_stat_activity.
	ApplicationName string
	Tracer          trace.Tracer // for queries that are part of something bigger; nil means no spans
}

// Store runs queries on a pool of connections. Its embedded Queries each use any
// free connection and take effect at once.
type Store struct {
	*dbgen.Queries
	pool *pgxpool.Pool
}

// Tx runs queries in one transaction. It is a type of its own so that functions can
// demand to be part of the caller's transaction.
type Tx struct {
	*dbgen.Queries
}

// Open connects to the database and checks that it answers.
func Open(ctx context.Context, options Options) (*Store, error) {
	config, err := pgxpool.ParseConfig(options.URL.Reveal())
	if err != nil {
		// The driver hides a password only where it recognises one.
		return nil, errors.New("db.url is not a valid PostgreSQL connection URL")
	}
	config.MaxConns = options.MaxConns
	if options.ApplicationName != "" {
		config.ConnConfig.RuntimeParams["application_name"] = options.ApplicationName
	}
	config.AfterConnect = prepareConnection
	config.PingTimeout = pingTimeout
	if config.ConnConfig.ConnectTimeout == 0 {
		config.ConnConfig.ConnectTimeout = connectTimeout
	}
	config.ConnConfig.DialFunc = (&net.Dialer{KeepAliveConfig: keepalive}).DialContext
	if options.Tracer != nil {
		config.ConnConfig.Tracer = queryTracer{options.Tracer}
	}

	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		return nil, fmt.Errorf("open the database pool: %w", err)
	}
	store := &Store{Queries: dbgen.New(pool), pool: pool}

	ctx, cancel := context.WithTimeout(ctx, openTimeout)
	defer cancel()
	if err := store.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("connect to the database: %w", err)
	}
	return store, nil
}

// prepareConnection makes timestamps independent of the time zone of the process, as the
// driver otherwise returns them in local time, and applies serverSettings.
func prepareConnection(ctx context.Context, conn *pgx.Conn) error {
	conn.TypeMap().RegisterType(&pgtype.Type{
		Name:  "timestamptz",
		OID:   pgtype.TimestamptzOID,
		Codec: &pgtype.TimestamptzCodec{ScanLocation: time.UTC},
	})
	ctx, cancel := context.WithTimeout(ctx, pingTimeout) // connectTimeout is over by now.
	defer cancel()
	_, err := conn.Exec(ctx, serverSettings)
	return err
}

// WithTx runs change in a transaction, which is committed if change returns nil and
// rolled back otherwise, also after a panic.
func (s *Store) WithTx(ctx context.Context, change func(tx *Tx) error) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		return change(&Tx{Queries: s.Queries.WithTx(tx)})
	})
}

// InTx is WithTx for a function that has a result.
func InTx[T any](ctx context.Context, store *Store, run func(tx *Tx) (T, error)) (T, error) {
	var result T
	err := store.WithTx(ctx, func(tx *Tx) (err error) {
		result, err = run(tx)
		return err
	})
	return result, err
}

// WithSnapshot runs read in a transaction that cannot write, and that sees the database
// as it was at one moment, however many queries it makes.
func (s *Store) WithSnapshot(ctx context.Context, read func(queries *dbgen.Queries) error) error {
	options := pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}
	return pgx.BeginTxFunc(ctx, s.pool, options, func(tx pgx.Tx) error {
		return read(s.Queries.WithTx(tx))
	})
}

// Ping checks that the database answers.
func (s *Store) Ping(ctx context.Context) error {
	return s.pool.Ping(ctx)
}

// Connect opens a connection outside the pool, for uses that keep one for as long as
// the process runs. The caller closes it.
func (s *Store) Connect(ctx context.Context) (*pgx.Conn, error) {
	return pgx.ConnectConfig(ctx, s.pool.Config().ConnConfig)
}

// Close closes the pool. It waits until every connection has been returned.
func (s *Store) Close() {
	s.pool.Close()
}
