package dragonfly

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"math/big"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/internal/engine/redisconn"
	"github.com/jkratz55/nanaki/internal/secret"
	"github.com/jkratz55/nanaki/internal/testutil/enginetest"
)

const timeout = 5 * time.Second

func open(t *testing.T, address string, passwords ...secret.Value) *redis.Client {
	t.Helper()
	client, err := redisconn.Open(t.Context(), redisconn.Options{Address: address, Passwords: passwords, Timeout: timeout})
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, client.Close()) })
	return client
}

// One server serves all tests of this package.
func TestSetPassword_AndDiagnosticsWorkOnTheAdminPort(t *testing.T) {
	first, second := secret.New("first-password"), secret.New("second-password")
	clientAddress, adminAddress := enginetest.StartDragonfly(t, first.Reveal())
	connected := open(t, clientAddress, first)
	admin := open(t, adminAddress)

	t.Run("password", func(t *testing.T) {
		require.NoError(t, SetPassword(t.Context(), admin, second))
		open(t, clientAddress, second)
		_, err := redisconn.Open(t.Context(), redisconn.Options{Address: clientAddress, Passwords: []secret.Value{first}, Timeout: timeout})
		require.ErrorContains(t, err, "WRONGPASS")
		assert.NoError(t, connected.Ping(t.Context()).Err(), "whoever is connected stays connected")
		assert.Error(t, SetPassword(t.Context(), admin, secret.Value{}))
	})
	t.Run("info", func(t *testing.T) {
		info, err := redisconn.ReadInfo(t.Context(), admin, "ALL")
		require.NoError(t, err)
		assert.Equal(t, "df-v2.2.1", info["server"]["dragonfly_version"])
		assert.Equal(t, redisconn.RoleMaster, info.Replication().Role)
	})
	t.Run("slow log", func(t *testing.T) {
		require.NoError(t, admin.ConfigSet(t.Context(), "slowlog_log_slower_than", "0").Err())
		require.NoError(t, SetPassword(t.Context(), admin, second))
		entries, err := redisconn.ReadSlowLog(t.Context(), admin, 50)
		require.NoError(t, err)
		for _, entry := range entries {
			assert.NotContains(t, entry.Command, second.Reveal())
		}
	})
	t.Run("configuration without credentials", func(t *testing.T) {
		config, err := redisconn.ReadConfig(t.Context(), admin)
		require.NoError(t, err)
		assert.NotEmpty(t, config)
		assert.NotContains(t, config, "requirepass")
	})
	t.Run("clients", func(t *testing.T) {
		clients, err := redisconn.ReadClients(t.Context(), admin)
		require.NoError(t, err)
		assert.NotEmpty(t, clients)
	})
	t.Run("flush", func(t *testing.T) {
		require.NoError(t, admin.Set(t.Context(), "a", 1, 0).Err())
		require.NoError(t, admin.FlushDB(t.Context()).Err())
		require.NoError(t, admin.FlushAll(t.Context()).Err())
		size, err := admin.DBSize(t.Context()).Result()
		require.NoError(t, err)
		assert.Zero(t, size)
	})
	t.Run("there is no certificate to reload without TLS", func(t *testing.T) {
		assert.ErrorContains(t, ReloadCertificate(t.Context(), admin), "can not be set")
	})
	// SPEC §6.11 says that these do not exist here.
	t.Run("unsupported diagnostics are recognised", func(t *testing.T) {
		for _, command := range [][]any{{"LATENCY", "DOCTOR"}, {"LATENCY", "HISTORY", "x"}, {"MEMORY", "DOCTOR"}} {
			err := admin.Do(t.Context(), command...).Err()
			assert.True(t, redisconn.IsUnsupported(err), "%v: %v", command, err)
		}
	})
}

// newCertificate returns a self-signed certificate and its key.
func newCertificate(t *testing.T, serial int64) (certificate, key []byte) {
	t.Helper()
	private, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	template := &x509.Certificate{SerialNumber: big.NewInt(serial), NotAfter: time.Now().Add(time.Hour)}
	signed, err := x509.CreateCertificate(rand.Reader, template, template, private.Public(), private)
	require.NoError(t, err)
	encoded, err := x509.MarshalPKCS8PrivateKey(private)
	require.NoError(t, err)
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: signed}), pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: encoded})
}

func TestReloadCertificate(t *testing.T) {
	password := secret.New("first-password")
	certificate, key := newCertificate(t, 1)
	server := enginetest.StartTLSDragonfly(t, password.Reveal(), certificate, key)
	serial := func() int64 {
		dialer := &tls.Dialer{Config: &tls.Config{InsecureSkipVerify: true}} //nolint:gosec // The test looks at the certificate itself.
		connection, err := dialer.DialContext(t.Context(), "tcp", server.ClientAddress)
		require.NoError(t, err)
		defer func() { _ = connection.Close() }()
		return connection.(*tls.Conn).ConnectionState().PeerCertificates[0].SerialNumber.Int64()
	}
	require.EqualValues(t, 1, serial())
	certificate, key = newCertificate(t, 2)
	server.Renew(t, certificate, key)
	assert.EqualValues(t, 1, serial(), "it does not notice")
	require.NoError(t, ReloadCertificate(t.Context(), open(t, server.AdminAddress)))
	assert.EqualValues(t, 2, serial())
}
