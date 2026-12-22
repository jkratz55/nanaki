package keyvault

import (
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore"
	"github.com/Azure/azure-sdk-for-go/sdk/azcore/policy"
	"github.com/Azure/azure-sdk-for-go/sdk/azidentity"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// entraRefusal is a transport on which Entra ID refuses the identity.
type entraRefusal struct{}

func (entraRefusal) Do(request *http.Request) (*http.Response, error) {
	answer := &http.Response{
		StatusCode: http.StatusBadRequest, Header: http.Header{"Content-Type": {"application/json"}}, Request: request,
		Body: io.NopCloser(strings.NewReader(`{"error": "invalid_client",
			"error_description": "AADSTS70021: No matching federated identity record found. ` + strings.Repeat("x", 600) + `\r\nTrace ID: 1"}`)),
	}
	return answer, nil
}

func TestFailure_ExplainsARefusedIdentity(t *testing.T) {
	token := filepath.Join(t.TempDir(), "token")
	require.NoError(t, os.WriteFile(token, []byte("token"), 0o600))
	credential, err := azidentity.NewWorkloadIdentityCredential(&azidentity.WorkloadIdentityCredentialOptions{
		ClientOptions: azcore.ClientOptions{Transport: entraRefusal{}},
		ClientID:      "client", TenantID: "tenant", TokenFilePath: token, DisableInstanceDiscovery: true,
	})
	require.NoError(t, err)
	client, _, _ := start(t)
	client.identify = func() (azcore.TokenCredential, error) { return credential, nil }

	_, err = client.Set(context.Background(), target, content)
	assertFailure(t, err, ReasonAuthenticationFailed, "AADSTS70021: No matching federated identity record found.")
	assert.Less(t, len(err.Error()), maxMessageLength+10)
}

var _ policy.Transporter = entraRefusal{}
