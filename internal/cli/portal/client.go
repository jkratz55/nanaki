package portal

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"go.uber.org/zap"

	"github.com/jkratz55/nanaki/internal/buildinfo"
	"github.com/jkratz55/nanaki/internal/cli/apiclient"
	"github.com/jkratz55/nanaki/internal/logging"
	"github.com/jkratz55/nanaki/internal/secret"
)

const basePath = "/api/v1"

// TokenSource returns the access token for a request.
type TokenSource interface {
	Token(ctx context.Context) (secret.Value, error)
}

// Client calls the Portal at one address on behalf of one user.
type Client struct {
	*apiclient.Client
}

// New returns a client for the Portal at a server's address. Without tokens, it can only ask
// how to sign in.
func New(server string, tokens TokenSource, httpClient *http.Client) (*Client, error) {
	client, err := apiclient.NewClient(server+basePath, apiclient.WithHTTPClient(httpClient),
		apiclient.WithRequestEditorFn(func(ctx context.Context, request *http.Request) error {
			request.Header.Set("Accept", "application/json")
			request.Header.Set("User-Agent", "nanaki-cli/"+buildinfo.Get().Version)
			if tokens == nil {
				return nil
			}
			token, err := tokens.Token(ctx)
			if err != nil {
				return err
			}
			request.Header.Set("Authorization", "Bearer "+token.Reveal())
			return nil
		}))
	if err != nil {
		return nil, fmt.Errorf("the address of the Portal: %w", err)
	}
	return &Client{client}, nil
}

// loggingTransport logs which requests are sent and how they are answered, but neither
// headers nor contents: both have secrets.
type loggingTransport struct {
	next   http.RoundTripper
	logger *zap.Logger
}

// WithLogging returns a client that is like the given one and logs its requests.
func WithLogging(httpClient *http.Client, logger *zap.Logger) *http.Client {
	logged := *httpClient
	logged.Transport = &loggingTransport{next: httpClient.Transport, logger: logger}
	return &logged
}

// RoundTrip sends a request.
func (t *loggingTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	began := time.Now()
	response, err := t.next.RoundTrip(request)
	logger := t.logger.With(zap.String("method", request.Method), zap.String("url", request.URL.Redacted()),
		zap.Duration("duration_seconds", time.Since(began)))
	if err != nil {
		logger.Debug("request failed", zap.Error(err))
		return nil, err
	}
	logger.Debug("request answered", zap.Int("status", response.StatusCode), logging.RequestID(response.Header.Get("X-Request-Id")))
	return response, nil
}
