package outbound

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net/http"
	"os"
	"time"
)

// NewClient returns a client that trusts the system's certificate authorities and
// those in the PEM file extraCAFile, which may be empty. It honours HTTPS_PROXY,
// HTTP_PROXY and NO_PROXY. A timeout of 0 means none.
//
// It does not follow redirects: requests carry secrets, which must not reach whoever
// an answer points to.
func NewClient(extraCAFile string, timeout time.Duration) (*http.Client, error) {
	roots, err := x509.SystemCertPool()
	if err != nil {
		return nil, fmt.Errorf("read the system's certificate authorities: %w", err)
	}
	if extraCAFile != "" {
		bundle, err := os.ReadFile(extraCAFile) //nolint:gosec // The path comes from the server's own configuration.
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
		Transport:     transport,
		Timeout:       timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}, nil
}
