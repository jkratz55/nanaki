package settings

import (
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"strings"
)

// ParseServerURL checks the address of a server that is going to receive tokens, and
// returns it without a slash at the end. https is assumed if it is left out. Without it, the
// server has to be on this machine: others could read the tokens on their way.
func ParseServerURL(text string) (string, error) {
	if !strings.Contains(text, "://") {
		text = "https://" + text
	}
	address, err := url.Parse(text)
	if err != nil || address.Hostname() == "" {
		return "", fmt.Errorf("%q is not an address such as https://nanaki.example.com", text)
	}
	if address.User != nil || address.RawQuery != "" || address.Fragment != "" {
		return "", errors.New("the address must not contain a user, a query or a fragment")
	}
	if address.Scheme != "https" && (address.Scheme != "http" || !isThisMachine(address.Hostname())) {
		return "", fmt.Errorf("%s must begin with https://, because tokens are sent there", text)
	}
	address.Host = strings.ToLower(address.Host)
	return strings.TrimRight(address.String(), "/"), nil
}

func isThisMachine(host string) bool {
	if address, err := netip.ParseAddr(host); err == nil {
		return address.IsLoopback()
	}
	host = strings.ToLower(host)
	return host == "localhost" || strings.HasSuffix(host, ".localhost")
}
