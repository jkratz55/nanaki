package clientip

import (
	"fmt"
	"net"

	"github.com/labstack/echo/v5"
)

// NewExtractor returns what finds the address of a client. X-Forwarded-For counts
// only as far as trusted proxies have written it.
func NewExtractor(trustedProxies []string) (echo.IPExtractor, error) {
	if len(trustedProxies) == 0 {
		return echo.ExtractIPDirect(), nil
	}
	// By default, Echo trusts every private address, which here is any other pod.
	options := []echo.TrustOption{echo.TrustLoopback(false), echo.TrustLinkLocal(false), echo.TrustPrivateNet(false)}
	for _, cidr := range trustedProxies {
		_, network, err := net.ParseCIDR(cidr)
		if err != nil {
			return nil, fmt.Errorf("http.trustedProxyCidrs: %w", err)
		}
		options = append(options, echo.TrustIPRange(network))
	}
	return echo.ExtractIPFromXFFHeader(options...), nil
}
