package configload

import (
	"reflect"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestReadEnvironment_ConvertsValues(t *testing.T) {
	s, err := newSchema(testConfig{})
	require.NoError(t, err)

	got, err := readEnvironment(s, []string{
		"NANAKI_PUBLICURL=https://nanaki.example.com/?a=b",
		"NANAKI_MAXCONNS=5",
		"NANAKI_DEBUG=true",
		"NANAKI_FACTOR=1.5",
		"NANAKI_TIMEOUT=10s",
		"NANAKI_SCOPES=openid, email,",
		"NANAKI_AUTH__CLIENTSECRET=s3cr3t",
		"PATH=/usr/bin",
		"NANAKIX=ignored",
	})

	require.NoError(t, err)
	assert.Equal(t, map[string]any{
		"publicUrl":         "https://nanaki.example.com/?a=b",
		"maxConns":          int64(5),
		"debug":             true,
		"factor":            1.5,
		"timeout":           "10s",
		"scopes":            []string{"openid", "email"},
		"auth.clientSecret": "s3cr3t",
	}, got)
}

func TestReadEnvironment_IgnoresKubernetesServiceLinks(t *testing.T) {
	s, err := newSchema(testConfig{})
	require.NoError(t, err)

	// What the kubelet injects for the chart's own Services, nanaki-portal-http
	// and nanaki-portal-grpc.
	got, err := readEnvironment(s, []string{
		"NANAKI_PORTAL_HTTP_SERVICE_HOST=10.0.12.7",
		"NANAKI_PORTAL_HTTP_SERVICE_PORT=80",
		"NANAKI_PORTAL_HTTP_SERVICE_PORT_HTTP=80",
		"NANAKI_PORTAL_HTTP_PORT=tcp://10.0.12.7:80",
		"NANAKI_PORTAL_GRPC_PORT_9090_TCP=tcp://10.0.12.8:9090",
		"NANAKI_PORTAL_GRPC_PORT_9090_TCP_PROTO=tcp",
		"NANAKI_PORTAL_GRPC_PORT_9090_TCP_PORT=9090",
		"NANAKI_PORTAL_GRPC_PORT_9090_TCP_ADDR=10.0.12.8",
	})

	require.NoError(t, err)
	assert.Empty(t, got)
}

func TestReadEnvironment_ReportsEveryProblem(t *testing.T) {
	s, err := newSchema(testConfig{})
	require.NoError(t, err)

	_, err = readEnvironment(s, []string{
		"NANAKI_AUTH_CLIENTID=single underscore",
		"NANAKI_MAXCONNS=lots",
		"NANAKI_SELECTOR=a=b",
	})

	require.ErrorContains(t, err, "NANAKI_AUTH_CLIENTID does not match any setting")
	require.ErrorContains(t, err, "NANAKI_MAXCONNS: want a whole number")
	require.ErrorContains(t, err, "NANAKI_SELECTOR: this setting can only be set in the configuration file")
	assert.NotContains(t, err.Error(), "lots", "values are not repeated in errors")
}

func TestParseVariable_ChecksRange(t *testing.T) {
	_, err := parseVariable("300", reflect.TypeFor[int8]())
	require.Error(t, err)

	_, err = parseVariable("-1", reflect.TypeFor[uint]())
	require.Error(t, err)

	got, err := parseVariable("250ms", reflect.TypeFor[time.Duration]())
	require.NoError(t, err)
	assert.Equal(t, "250ms", got, "durations are parsed when decoding")
}

func TestSplitList(t *testing.T) {
	assert.Equal(t, []string{"a", "b"}, splitList(" a ,b,"))
	assert.Equal(t, []string{}, splitList(""))
	assert.Equal(t, []string{}, splitList(" , "))
}
