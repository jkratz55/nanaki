package config

import (
	"errors"
	"fmt"
	"net/mail"
	"net/netip"
	"net/url"
	"slices"
	"time"
)

// minConns is the smallest useful connection pool. Every background job that must not
// run twice keeps one connection for its lock and needs another to work with, so a
// pool the size of the number of such jobs could block itself.
const minConns = 10

// validation collects problems, so that all of them are reported at once. Messages
// name the key but not the value, which could be a secret in the wrong place.
type validation struct {
	devMode  bool
	problems []error
}

func (v *validation) err() error {
	if len(v.problems) == 0 {
		return nil
	}
	return fmt.Errorf("invalid configuration: %w", errors.Join(v.problems...))
}

func (v *validation) require(ok bool, format string, arguments ...any) {
	if !ok {
		v.problems = append(v.problems, fmt.Errorf(format, arguments...))
	}
}

func (v *validation) filled(key, value string) {
	v.require(value != "", "%s is required", key)
}

func (v *validation) positive(key string, value time.Duration) {
	v.require(value > 0, "%s must be positive", key)
}

func (v *validation) contains(key string, values []string, want string) {
	v.require(slices.Contains(values, want), "%s must contain %s", key, want)
}

// httpURL accepts plain HTTP only in development: tokens and secrets are sent there.
func (v *validation) httpURL(key, value string) {
	if value == "" {
		v.filled(key, value)
		return
	}
	parsed, err := url.Parse(value)
	ok := err == nil && parsed.Host != "" && parsed.User == nil && parsed.RawQuery == "" && parsed.Fragment == ""
	switch {
	case !ok || (parsed.Scheme != "https" && parsed.Scheme != "http"):
		v.require(false, "%s must be a URL such as https://example.com", key)
	case parsed.Scheme == "http":
		v.require(v.devMode, "%s must start with https://", key)
	}
}

// origin accepts a URL without a path. Nanaki appends its own paths to it.
func (v *validation) origin(key, value string) {
	v.httpURL(key, value)
	if parsed, err := url.Parse(value); err == nil {
		v.require(parsed.Path == "", "%s must have no path and no slash at the end", key)
	}
}

func (v *validation) cidr(key, value string) {
	_, err := netip.ParsePrefix(value)
	v.require(err == nil, "%s must hold ranges such as 10.0.0.0/8", key)
}

func (v *validation) email(key, value string) {
	parsed, err := mail.ParseAddress(value)
	v.require(err == nil && parsed.Address == value, "%s must be an e-mail address", key)
}
