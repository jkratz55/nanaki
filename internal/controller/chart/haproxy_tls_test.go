package chart

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const haproxyConfig = `defaults REDIS
  mode tcp
listen health_check_http_url
  bind [::]:8888  v4v6
frontend ft_redis_master
  bind [::]:6379 ssl crt /etc/nanaki/tls/tls.pem v4v6
  use_backend bk_redis_master
frontend ft_redis_slave
  bind [::]:6380 v4v6
  bind 0.0.0.0:6380
  use_backend bk_redis_slave
backend bk_redis_slave
  server R0 orders-cache-announce-0:6379 check
`

func TestPatchReadOnlyFrontendTLS_CopiesTheCertificate(t *testing.T) {
	patched, err := PatchReadOnlyFrontendTLS(haproxyConfig)
	require.NoError(t, err)
	want := strings.NewReplacer(
		"bind [::]:6380 v4v6", "bind [::]:6380 v4v6 ssl crt /etc/nanaki/tls/tls.pem",
		"bind 0.0.0.0:6380", "bind 0.0.0.0:6380 ssl crt /etc/nanaki/tls/tls.pem",
	).Replace(haproxyConfig)
	assert.Equal(t, want, patched)
}

func TestPatchReadOnlyFrontendTLS_RefusesUnexpectedFiles(t *testing.T) {
	for name, tt := range map[string]struct{ old, new, want string }{
		"no certificate to copy": {" ssl crt /etc/nanaki/tls/tls.pem", "", "no certificate"},
		"no read-only port":      {"6380", "6381", "does not bind"},
		"already patched":        {"[::]:6380 v4v6", "[::]:6380 ssl crt /x.pem v4v6", "obsolete"},
		"port in a listen block": {"frontend ft_redis_slave", "listen ft_redis_slave", "does not bind"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := PatchReadOnlyFrontendTLS(strings.ReplaceAll(haproxyConfig, tt.old, tt.new))
			assert.ErrorContains(t, err, tt.want)
		})
	}
}
