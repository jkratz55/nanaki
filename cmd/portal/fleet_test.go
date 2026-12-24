package main

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel/trace/noop"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"

	"github.com/jkratz55/nanaki/internal/portal/config"
	"github.com/jkratz55/nanaki/internal/secret"
)

func TestOpenFleet_Bitbucket(t *testing.T) {
	var asked []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.URL.Path+" "+r.Header.Get("Authorization"))
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer server.Close()
	settings := config.Default()
	settings.GitOps.WorkDir = t.TempDir()
	settings.GitOps.Bitbucket.BaseURL, settings.GitOps.Bitbucket.Token = server.URL, secret.New("s3cr3t")
	settings.GitOps.Bitbucket.ProjectKey, settings.GitOps.Bitbucket.RepositorySlug = "OPS", "fleet"
	core, logs := observer.New(zap.ErrorLevel)

	fleet, err := openFleet(t.Context(), settings, noop.NewTracerProvider().Tracer(""), prometheus.NewRegistry(), zap.New(core))
	require.NoError(t, err)
	assert.Nil(t, fleet.development)
	fleet.report(t.Context(), zap.New(core))
	assert.Len(t, logs.All(), 1)
	_, err = fleet.repo.Sync(t.Context())
	require.Error(t, err)
	assert.Contains(t, asked, "/rest/api/latest/projects/OPS/repos/fleet Bearer s3cr3t")
	assert.Contains(t, asked, "/scm/OPS/fleet.git/info/refs Bearer s3cr3t")
}

func TestOpenFleet_LocalWithoutRepository(t *testing.T) {
	settings := config.Default()
	settings.GitOps.Provider, settings.GitOps.Local.Repository = config.GitProviderLocal, t.TempDir()+"/nothing"
	_, err := openFleet(t.Context(), settings, noop.NewTracerProvider().Tracer(""), prometheus.NewRegistry(), zap.NewNop())
	require.ErrorContains(t, err, "gitops.local.repository")
}
