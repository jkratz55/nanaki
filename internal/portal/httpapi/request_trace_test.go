package httpapi

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTraceRequests(t *testing.T) {
	r := start(t)
	r.userID(t, "ada@example.com")
	r.spans.Reset()
	header := http.Header{
		"Authorization": {"Bearer " + r.token("ada@example.com")},
		"Traceparent":   {"00-0af7651916cd43dd8448eb211c80319c-b7ad6b7169203331-01"},
	}
	r.get(t, http.DefaultClient, "/api/v1/teams/00000000-0000-0000-0000-000000000000?q=secret", header, nil)
	r.get(t, http.DefaultClient, "/some/page", nil, nil)

	require.Len(t, r.spans.Ended(), 1, "none for the web application")
	span := r.spans.Ended()[0]
	assert.Equal(t, "GET /api/v1/teams/:id", span.Name())
	assert.Equal(t, "0af7651916cd43dd8448eb211c80319c", span.SpanContext().TraceID().String(), "the gateway has begun it")
	assert.Equal(t, "b7ad6b7169203331", span.Parent().SpanID().String())
	attributes := map[string]string{}
	for _, attribute := range span.Attributes() {
		attributes[string(attribute.Key)] = attribute.Value.String()
		assert.NotContains(t, attribute.Value.String(), "secret")
	}
	assert.Equal(t, "404", attributes["http.response.status_code"])
	assert.NotEmpty(t, attributes["nanaki.request_id"])
}
