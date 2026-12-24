package db

import (
	"context"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
)

// queryTracer makes a span of every query that is part of something bigger, such as a
// request. Background jobs look into the database every few seconds, which would only
// hide the rest. Spans contain neither the SQL nor its arguments.
type queryTracer struct {
	tracer trace.Tracer
}

// TraceQueryStart implements pgx.QueryTracer.
func (t queryTracer) TraceQueryStart(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryStartData) context.Context {
	if !trace.SpanContextFromContext(ctx).IsValid() {
		return ctx
	}
	name := queryName(data.SQL)
	ctx, _ = t.tracer.Start(ctx, "db "+name, trace.WithSpanKind(trace.SpanKindClient),
		trace.WithAttributes(attribute.String("db.system.name", "postgresql"), attribute.String("db.operation.name", name)))
	return context.WithValue(ctx, tracedKey{}, true)
}

// tracedKey marks the context of a query that has a span. Otherwise the end of a query
// would end the span of whatever it belongs to.
type tracedKey struct{}

// TraceQueryEnd implements pgx.QueryTracer.
func (queryTracer) TraceQueryEnd(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryEndData) {
	if ctx.Value(tracedKey{}) == nil {
		return
	}
	span := trace.SpanFromContext(ctx)
	defer span.End()
	if data.Err == nil {
		return
	}
	// What PostgreSQL says may quote a value.
	reason := "no answer"
	var refusal *pgconn.PgError
	if errors.As(data.Err, &refusal) {
		reason = "SQLSTATE " + refusal.Code
	}
	span.SetStatus(codes.Error, reason)
}

// queryName returns the name that a query has in the directory queries, or the first word of
// one without a name, such as commit.
func queryName(sql string) string {
	words := strings.Fields(strings.TrimPrefix(sql, "-- name: "))
	if len(words) == 0 {
		return "query"
	}
	return words[0]
}
