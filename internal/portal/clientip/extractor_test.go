package clientip

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewExtractor(t *testing.T) {
	for _, test := range []struct {
		trusted         []string
		forwarded, want string
	}{
		{nil, "203.0.113.7", "10.0.0.1"},
		{[]string{"10.0.0.0/24"}, "203.0.113.7", "203.0.113.7"},
		{[]string{"10.0.0.0/24"}, "198.51.100.1, 203.0.113.7", "203.0.113.7"}, // The first was made up by the client.
		{[]string{"10.0.1.0/24"}, "203.0.113.7", "10.0.0.1"},                  // Another pod, not the gateway.
	} {
		extract, err := NewExtractor(test.trusted)
		require.NoError(t, err)
		request := &http.Request{RemoteAddr: "10.0.0.1:1234", Header: http.Header{"X-Forwarded-For": {test.forwarded}}}
		assert.Equal(t, test.want, extract(request), "%v", test)
	}
	_, err := NewExtractor([]string{"nonsense"})
	assert.Error(t, err)
}
