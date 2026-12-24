package keyvault

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore"
	"github.com/Azure/azure-sdk-for-go/sdk/azcore/policy"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"github.com/jkratz55/nanaki/internal/secret"
)

const password = "correcthorsebatterystaple"

var (
	orders  = Owner{Cluster: "prod", Namespace: "redis", Engine: "redis", Instance: "orders"}
	content = Secret{Owner: orders, Password: secret.New(password), Version: 3, Host: "orders-haproxy.redis.svc.cluster.local", Port: 6379}
	target  = Location{VaultURL: "https://my-vault.vault.azure.net", SecretName: "nanaki-orders"}
)

// storedSecret is a secret in a fakeVault.
type storedSecret struct {
	Value       string            `json:"value"`
	ContentType string            `json:"contentType"`
	Tags        map[string]string `json:"tags"`
	versions    int
	isDeleted   bool
}

// fakeVault answers like Azure Key Vault: it demands a token, and a deleted secret
// keeps its name until it is restored.
type fakeVault struct {
	mu       sync.Mutex
	secrets  map[string]*storedSecret
	requests []string
	// answer replaces the answer to an authorized request if it returns true.
	answer func(http.ResponseWriter, *http.Request) bool
}

func (v *fakeVault) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if r.Header.Get("Authorization") != "Bearer token" {
		w.Header().Set("WWW-Authenticate",
			`Bearer authorization="https://login.microsoftonline.com/tenant", resource="https://vault.azure.net"`)
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	v.requests = append(v.requests, r.Method+" "+r.Host+strings.TrimSuffix(r.URL.Path, "/"))
	if v.answer != nil && v.answer(w, r) {
		return
	}
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	known := v.secrets[strings.ToLower(parts[1])]
	switch {
	case r.Method == http.MethodPost: // /deletedsecrets/<name>/recover
		if known == nil || !known.isDeleted {
			refuse(w, http.StatusNotFound, "SecretNotFound", "")
			return
		}
		known.isDeleted = false
	case r.Method == http.MethodPut:
		if known != nil && known.isDeleted {
			refuse(w, http.StatusConflict, "Conflict", "ObjectIsDeletedButRecoverable")
			return
		}
		created := &storedSecret{versions: 1}
		if known != nil {
			created.versions = known.versions + 1
		}
		if err := json.NewDecoder(r.Body).Decode(created); err != nil {
			panic(err)
		}
		v.secrets[strings.ToLower(parts[1])] = created
		known = created
	case known == nil || known.isDeleted:
		refuse(w, http.StatusNotFound, "SecretNotFound", "")
		return
	case r.Method == http.MethodDelete:
		known.isDeleted = true
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"id":    fmt.Sprintf("https://%s/secrets/%s/version%d", r.Host, parts[1], known.versions),
		"value": known.Value, "tags": known.Tags,
	})
}

func refuse(w http.ResponseWriter, status int, code, inner string) {
	writeJSON(w, status, map[string]any{"error": map[string]any{
		"code": code, "message": "No.\r\nCaller: appid=1234", "innererror": map[string]string{"code": inner},
	}})
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		panic(err)
	}
}

// staticToken is an identity that Azure accepts.
type staticToken struct{}

func (staticToken) GetToken(context.Context, policy.TokenRequestOptions) (azcore.AccessToken, error) {
	return azcore.AccessToken{Token: "token", ExpiresOn: time.Now().Add(time.Hour)}, nil
}

// start runs a fakeVault behind TLS, with a certificate that only the extra
// certificate authority makes trustworthy, and a Client that takes it for Azure.
func start(t *testing.T) (*Client, *fakeVault, *prometheus.Registry) {
	t.Helper()
	certificate, caFile := selfSigned(t, "*.vault.azure.net")
	vault := &fakeVault{secrets: map[string]*storedSecret{}}
	server := httptest.NewUnstartedServer(vault)
	server.TLS = &tls.Config{Certificates: []tls.Certificate{certificate}, MinVersion: tls.VersionTLS12}
	server.StartTLS()
	t.Cleanup(server.Close)

	registry := prometheus.NewRegistry()
	client, err := New(Options{ExtraCAFile: caFile, Timeout: 5 * time.Second, Metrics: registry, Logger: zap.NewNop()})
	require.NoError(t, err)
	client.identify = func() (azcore.TokenCredential, error) { return staticToken{}, nil }
	transport := transportOf(t, client)
	transport.Proxy = nil
	transport.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, server.Listener.Addr().String())
	}
	return client, vault, registry
}

func transportOf(t *testing.T, client *Client) *http.Transport {
	t.Helper()
	httpClient, ok := client.options.Transport.(*http.Client)
	require.True(t, ok)
	transport, ok := httpClient.Transport.(*http.Transport)
	require.True(t, ok)
	return transport
}

func selfSigned(t *testing.T, host string) (certificate tls.Certificate, caFile string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1), DNSNames: []string{host}, IsCA: true, BasicConstraintsValid: true,
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, key.Public(), key)
	require.NoError(t, err)
	caFile = filepath.Join(t.TempDir(), "ca.pem")
	require.NoError(t, os.WriteFile(caFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600))
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, caFile
}

func assertFailure(t *testing.T, err error, reason, message string) {
	t.Helper()
	failure := &Failure{}
	require.ErrorAs(t, err, &failure)
	assert.Equal(t, reason, failure.Reason)
	assert.Contains(t, failure.Message, message)
	assert.NotContains(t, failure.Message, "\n")
}

func TestClient_SetAddsVersions(t *testing.T) {
	client, vault, registry := start(t)
	version, err := client.Set(t.Context(), target, content)
	require.NoError(t, err)
	assert.Equal(t, "version1", version)
	assert.Equal(t, &storedSecret{
		Value: password, ContentType: "text/plain", versions: 1, Tags: map[string]string{
			"managed-by": "nanaki", "cluster": "prod", "namespace": "redis", "engine": "redis", "instance": "orders",
			"host": "orders-haproxy.redis.svc.cluster.local", "port": "6379", "password-version": "3",
		},
	}, vault.secrets["nanaki-orders"])

	version, err = client.Set(t.Context(), Location{"https://My-Vault.vault.azure.net/", "nanaki-orders"}, content)
	require.NoError(t, err)
	assert.Equal(t, "version2", version)
	assert.Len(t, client.vaults, 1, "the same vault")
	const address = " my-vault.vault.azure.net/secrets/nanaki-orders"
	assert.Equal(t, []string{"GET" + address, "PUT" + address, "GET" + address, "PUT" + address}, vault.requests)
	assert.InDelta(t, 2, testutil.ToFloat64(client.metrics.requests.WithLabelValues("set", "succeeded")), 0)
	count, err := testutil.GatherAndCount(registry, "nanaki_controller_keyvault_requests_total")
	require.NoError(t, err)
	assert.Equal(t, 3, count, "set, and get with and without an answer")
}

func TestClient_SetLeavesTheSecretsOfOthersAlone(t *testing.T) {
	client, vault, _ := start(t)
	store := func(owner Owner) (version string, err error) {
		theirs := content
		theirs.Owner = owner
		return client.Set(t.Context(), target, theirs)
	}
	_, err := store(Owner{Cluster: "prod", Namespace: "redis", Engine: "redis", Instance: "orders"})
	require.NoError(t, err)
	before := *vault.secrets["nanaki-orders"]
	_, err = store(Owner{Cluster: "test", Namespace: "redis", Engine: "redis", Instance: "orders"})
	assertFailure(t, err, ReasonOwnedByOther, "the secret nanaki-orders belongs to an instance in the cluster prod")
	assert.Equal(t, before, *vault.secrets["nanaki-orders"])
	require.NoError(t, client.Delete(t.Context(), target, Owner{Cluster: "test", Namespace: "redis", Engine: "redis", Instance: "orders"}))
	assert.False(t, vault.secrets["nanaki-orders"].isDeleted)

	_, err = store(Owner{Cluster: "prod", Namespace: "dragonfly", Engine: "dragonfly", Instance: "orders"})
	require.NoError(t, err, "the name was used before in this cluster")

	vault.secrets["nanaki-orders"].Tags = nil
	_, err = store(orders)
	assertFailure(t, err, ReasonOwnedByOther, "the secret nanaki-orders was not created by Nanaki")
}

func TestClient_SetRestoresADeletedSecret(t *testing.T) {
	client, vault, _ := start(t)
	_, err := client.Set(t.Context(), target, content)
	require.NoError(t, err)
	require.NoError(t, client.Delete(t.Context(), target, orders))

	_, err = client.Set(t.Context(), target, content)
	assertFailure(t, err, ReasonRestoring, "has to be restored")
	assert.False(t, vault.secrets["nanaki-orders"].isDeleted)
	version, err := client.Set(t.Context(), target, content)
	require.NoError(t, err)
	assert.Equal(t, "version2", version)
	assert.InDelta(t, 1, testutil.ToFloat64(client.metrics.requests.WithLabelValues("set", "declined")), 0)
	assert.Zero(t, testutil.ToFloat64(client.metrics.requests.WithLabelValues("set", "failed")), "nothing is wrong")
}

func TestClient_SetWaitsForAzure(t *testing.T) {
	// While a secret is being deleted or restored it can be neither set nor restored.
	for _, status := range []int{http.StatusNotFound, http.StatusConflict} {
		client, vault, _ := start(t)
		vault.answer = func(w http.ResponseWriter, r *http.Request) bool {
			switch r.Method {
			case http.MethodGet:
				return false
			case http.MethodPut:
				refuse(w, http.StatusConflict, "Conflict", "ObjectIsBeingDeleted")
			default:
				refuse(w, status, "Conflict", "ObjectIsBeingDeleted")
			}
			return true
		}
		_, err := client.Set(t.Context(), target, content)
		assertFailure(t, err, ReasonRestoring, "")
	}
}

func TestClient_SetExplainsFailures(t *testing.T) {
	for status, want := range map[int]struct{ reason, message string }{
		http.StatusForbidden:       {ReasonForbidden, "Key Vault answered 403: Inner: No. (the Controller's identity needs the role"},
		http.StatusUnauthorized:    {ReasonAuthenticationFailed, "Key Vault answered 401"},
		http.StatusTooManyRequests: {ReasonThrottled, "Key Vault answered 429"},
		http.StatusBadRequest:      {ReasonRequestFailed, "Key Vault answered 400: Inner: No."},
	} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			client, vault, _ := start(t)
			vault.answer = func(w http.ResponseWriter, _ *http.Request) bool {
				refuse(w, status, "Code", "Inner")
				return true
			}
			_, err := client.Set(t.Context(), target, content)
			assertFailure(t, err, want.reason, want.message)
			assert.Len(t, vault.requests, 1, "a second attempt cannot help")
			assert.InDelta(t, 1, testutil.ToFloat64(client.metrics.requests.WithLabelValues("get", "failed")), 0)
		})
	}
}

func TestClient_SetRepeatsAfterAnOutage(t *testing.T) {
	client, vault, _ := start(t)
	attempts := 0
	vault.answer = func(w http.ResponseWriter, r *http.Request) bool {
		if r.Method != http.MethodPut {
			return false
		}
		if attempts++; attempts > 1 {
			return false
		}
		refuse(w, http.StatusServiceUnavailable, "Unavailable", "")
		return true
	}
	_, err := client.Set(t.Context(), target, content)
	require.NoError(t, err)
	assert.Equal(t, password, vault.secrets["nanaki-orders"].Value, "the second request has a body as well")
}

func TestClient_SetNeverRevealsThePassword(t *testing.T) {
	client, vault, _ := start(t)
	vault.answer = func(w http.ResponseWriter, _ *http.Request) bool {
		writeJSON(w, http.StatusForbidden, map[string]any{"error": map[string]string{"message": "cannot store " + password}})
		return true
	}
	_, err := client.Set(t.Context(), target, content)
	assertFailure(t, err, ReasonForbidden, "cannot store [REDACTED]")
	assert.NotContains(t, err.Error(), password)

	vault.answer = func(w http.ResponseWriter, _ *http.Request) bool {
		http.Redirect(w, &http.Request{Method: http.MethodPut}, "https://elsewhere.vault.azure.net/", http.StatusTemporaryRedirect)
		return true
	}
	_, err = client.Set(t.Context(), target, content)
	assertFailure(t, err, ReasonRequestFailed, "307")
	for _, request := range vault.requests {
		assert.NotContains(t, request, "elsewhere")
	}
}

func TestClient_SetGivesUpInTime(t *testing.T) {
	client, vault, _ := start(t)
	client.timeout = 100 * time.Millisecond
	vault.answer = func(http.ResponseWriter, *http.Request) bool {
		time.Sleep(300 * time.Millisecond)
		return true
	}
	_, err := client.Set(t.Context(), target, content)
	assertFailure(t, err, ReasonRequestFailed, "could not reach Key Vault: ")
}

func TestClient_Delete(t *testing.T) {
	client, vault, _ := start(t)
	require.NoError(t, client.Delete(t.Context(), target, orders), "there is nothing to delete")
	_, err := client.Set(t.Context(), target, content)
	require.NoError(t, err)

	require.NoError(t, client.Delete(t.Context(), target, Owner{Cluster: "prod", Namespace: "redis", Engine: "redis", Instance: "sessions"}))
	assert.False(t, vault.secrets["nanaki-orders"].isDeleted, "belongs to another instance")
	require.NoError(t, client.Delete(t.Context(), target, orders))
	assert.True(t, vault.secrets["nanaki-orders"].isDeleted)
	require.NoError(t, client.Delete(t.Context(), target, orders), "it can be repeated")

	vault.answer = func(w http.ResponseWriter, _ *http.Request) bool {
		refuse(w, http.StatusForbidden, "Forbidden", "ForbiddenByFirewall")
		return true
	}
	assertFailure(t, client.Delete(t.Context(), target, orders), ReasonForbidden, "ForbiddenByFirewall")
}

func TestNew_ToleratesAMissingIdentity(t *testing.T) {
	for _, name := range []string{"AZURE_CLIENT_ID", "AZURE_TENANT_ID", "AZURE_FEDERATED_TOKEN_FILE"} {
		t.Setenv(name, "") // so that it is restored
		require.NoError(t, os.Unsetenv(name))
	}
	client, err := New(Options{Timeout: time.Second, Metrics: prometheus.NewRegistry(), Logger: zap.NewNop()})
	require.NoError(t, err)
	assert.NotNil(t, transportOf(t, client).Proxy, "HTTPS_PROXY counts")
	_, err = client.Set(t.Context(), target, content)
	assertFailure(t, err, ReasonAuthenticationFailed, "the Controller has no Azure workload identity: no client ID specified")
}

func TestNew_RefusesAUselessBundle(t *testing.T) {
	file := filepath.Join(t.TempDir(), "ca.pem")
	_, err := New(Options{ExtraCAFile: file, Metrics: prometheus.NewRegistry(), Logger: zap.NewNop()})
	require.ErrorContains(t, err, "read the extra certificate authorities")
	require.NoError(t, os.WriteFile(file, []byte("not a certificate"), 0o600))
	_, err = New(Options{ExtraCAFile: file, Metrics: prometheus.NewRegistry(), Logger: zap.NewNop()})
	assert.ErrorContains(t, err, "contains no certificate")
}
