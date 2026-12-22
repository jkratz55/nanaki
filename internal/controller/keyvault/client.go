package keyvault

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore"
	"github.com/Azure/azure-sdk-for-go/sdk/azcore/policy"
	"github.com/Azure/azure-sdk-for-go/sdk/azidentity"
	"github.com/Azure/azure-sdk-for-go/sdk/security/keyvault/azsecrets"
	"github.com/prometheus/client_golang/prometheus"
	"go.uber.org/zap"

	"github.com/jkratz55/nanaki/internal/secret"
)

// latestVersion asks Key Vault for the newest version of a secret.
const latestVersion = ""

// Options configure a Client.
type Options struct {
	ExtraCAFile string // PEM bundle added to the system roots; may be empty
	Timeout     time.Duration
	Metrics     prometheus.Registerer
	Logger      *zap.Logger
}

// Client is used by several goroutines at once.
type Client struct {
	timeout  time.Duration
	options  azcore.ClientOptions
	identify func() (azcore.TokenCredential, error)
	metrics  *metrics
	logger   *zap.Logger

	mu     sync.Mutex
	vaults map[string]*azsecrets.Client // by address
}

// New returns a Client that uses the workload identity of the pod. A missing
// identity is reported when the Client is used, because a cluster whose instances
// do not use Key Vault needs none.
func New(options Options) (*Client, error) {
	transport, err := newTransport(options.ExtraCAFile)
	if err != nil {
		return nil, err
	}
	client := &Client{
		timeout: options.Timeout,
		options: azcore.ClientOptions{
			Transport: transport,
			// Only what a second attempt right away can mend. Being throttled is not.
			Retry: policy.RetryOptions{MaxRetries: 2, StatusCodes: []int{
				http.StatusInternalServerError, http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout,
			}},
		},
		metrics: newMetrics(options.Metrics),
		logger:  options.Logger.Named("controller.keyvault"),
		vaults:  map[string]*azsecrets.Client{},
	}
	client.identify = sync.OnceValues(func() (azcore.TokenCredential, error) {
		return azidentity.NewWorkloadIdentityCredential(&azidentity.WorkloadIdentityCredentialOptions{ClientOptions: client.options})
	})
	return client, nil
}

// newTransport honours HTTPS_PROXY and NO_PROXY, like the transport it is copied
// from.
func newTransport(extraCAFile string) (*http.Client, error) {
	roots, err := x509.SystemCertPool()
	if err != nil {
		return nil, fmt.Errorf("read the system's certificate authorities: %w", err)
	}
	if extraCAFile != "" {
		bundle, err := os.ReadFile(extraCAFile) //nolint:gosec // The path comes from the Controller's own configuration.
		if err != nil {
			return nil, fmt.Errorf("read the extra certificate authorities: %w", err)
		}
		if !roots.AppendCertsFromPEM(bundle) {
			return nil, fmt.Errorf("%s contains no certificate", extraCAFile)
		}
	}
	original, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		return nil, errors.New("the default HTTP transport has been replaced")
	}
	transport := original.Clone()
	transport.TLSClientConfig = &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}
	return &http.Client{
		Transport: transport,
		// Azure does not redirect. Whoever does must not be sent a password.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}, nil
}

// Set adds a version to a secret, creating the secret if necessary, and returns Key
// Vault's identifier of that version. An error is always a *Failure.
func (c *Client) Set(ctx context.Context, location Location, content Secret) (version string, err error) {
	vault, err := c.vault(location)
	if err != nil {
		return "", failureOf(err, content.Password)
	}
	parameters := azsecrets.SetSecretParameters{
		Value: new(content.Password.Reveal()), ContentType: new("text/plain"), Tags: content.tags(),
	}
	err = c.call(ctx, "set", func(ctx context.Context) error {
		response, err := vault.SetSecret(ctx, location.SecretName, parameters, nil)
		if err == nil && response.ID != nil {
			version = response.ID.Version()
		}
		return err
	})
	if hasStatus(err, http.StatusConflict) {
		err = c.restore(ctx, vault, location)
	}
	if err != nil {
		return "", failureOf(err, content.Password)
	}
	return version, nil
}

// restore undeletes a secret, whose name cannot be used otherwise. It always returns
// an error, since that takes Key Vault a while.
func (c *Client) restore(ctx context.Context, vault *azsecrets.Client, location Location) error {
	err := c.call(ctx, "recover", func(ctx context.Context) error {
		_, err := vault.RecoverDeletedSecret(ctx, location.SecretName, nil)
		return err
	})
	// Key Vault may still be busy deleting the secret, or restoring it already.
	if err != nil && !hasStatus(err, http.StatusConflict) && !hasStatus(err, http.StatusNotFound) {
		return err
	}
	return &Failure{ReasonRestoring, "Key Vault holds a deleted secret of this name, which has to be restored before it can be used again"}
}

// Delete deletes a secret if it belongs to owner. It is no error if there is none.
// Otherwise an error is always a *Failure.
func (c *Client) Delete(ctx context.Context, location Location, owner Owner) error {
	nothing := secret.Value{} // to hide in errors, since no request contains a password
	vault, err := c.vault(location)
	if err != nil {
		return failureOf(err, nothing)
	}
	var tags map[string]*string
	err = c.call(ctx, "get", func(ctx context.Context) error {
		response, err := vault.GetSecret(ctx, location.SecretName, latestVersion, nil)
		tags = response.Tags
		return err
	})
	if hasStatus(err, http.StatusNotFound) {
		return nil
	}
	if err != nil {
		return failureOf(err, nothing)
	}
	if !owner.owns(tags) {
		c.logger.Warn("left a secret alone that belongs to something else", zap.Stringer("secret", location))
		return nil
	}
	err = c.call(ctx, "delete", func(ctx context.Context) error {
		_, err := vault.DeleteSecret(ctx, location.SecretName, nil)
		return err
	})
	if err != nil && !hasStatus(err, http.StatusNotFound) {
		return failureOf(err, nothing)
	}
	return nil
}

func (c *Client) call(ctx context.Context, operation string, request func(context.Context) error) error {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	err := request(ctx)
	c.metrics.count(operation, err)
	return err
}

// vault returns the client of a vault.
func (c *Client) vault(location Location) (*azsecrets.Client, error) {
	credential, err := c.identify()
	if err != nil {
		return nil, &Failure{ReasonAuthenticationFailed, "the Controller has no Azure workload identity: " + firstLine(err.Error())}
	}
	address := location.vault()
	c.mu.Lock()
	defer c.mu.Unlock()
	if known := c.vaults[address]; known != nil {
		return known, nil
	}
	created, err := azsecrets.NewClient(address, credential, &azsecrets.ClientOptions{ClientOptions: c.options})
	if err != nil {
		return nil, err
	}
	c.vaults[address] = created
	return created, nil
}
