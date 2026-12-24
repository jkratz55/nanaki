package db

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"github.com/jkratz55/nanaki/internal/secret"
	"github.com/jkratz55/nanaki/internal/testutil/postgrestest"
)

func TestQueryTracer(t *testing.T) {
	spans := tracetest.NewSpanRecorder()
	tracer := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(spans)).Tracer("")
	store, err := Open(t.Context(), Options{URL: secret.New(postgrestest.NewDatabase(t)), MaxConns: 1, Tracer: tracer})
	require.NoError(t, err)
	defer store.Close()

	_, err = store.pool.Exec(t.Context(), "-- name: Alone :exec\nSELECT 1")
	require.NoError(t, err)
	require.Empty(t, spans.Ended(), "it belongs to nothing")

	ctx, request := tracer.Start(t.Context(), "request")
	_, err = store.pool.Exec(ctx, "-- name: CountThings :one\nSELECT $1::text", "hunter2")
	require.NoError(t, err)
	_, err = store.pool.Exec(ctx, "SELECT 'hunter2'::int")
	require.Error(t, err)
	assert.True(t, request.IsRecording(), "the queries have not ended it")
	request.End()

	var names []string
	for _, span := range spans.Ended() {
		names = append(names, span.Name())
		assert.NotContains(t, span.Status().Description, "hunter2")
		for _, attribute := range span.Attributes() {
			assert.NotContains(t, attribute.Value.String(), "hunter2")
		}
	}
	assert.Equal(t, []string{"db CountThings", "db SELECT", "request"}, names)
	assert.Equal(t, "SQLSTATE 22P02", spans.Ended()[1].Status().Description)
}

func TestQueryName(t *testing.T) {
	for sql, want := range map[string]string{"-- name: GetInstance :one\nSELECT": "GetInstance", "commit": "commit", "": "query"} {
		assert.Equal(t, want, queryName(sql))
	}
}
