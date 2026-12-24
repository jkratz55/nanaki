package main

import (
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"sigs.k8s.io/controller-runtime/pkg/cache/informertest"
)

func TestCachesSynced(t *testing.T) {
	request := httptest.NewRequestWithContext(t.Context(), "GET", "/readyz", nil)
	for _, synced := range []bool{true, false} {
		err := cachesSynced(&informertest.FakeInformers{Synced: &synced})(request)
		assert.Equal(t, synced, err == nil)
	}
}
