package httpapi

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"

	"github.com/jkratz55/nanaki/internal/portal/httpapi/apigen"
)

func TestValidateRequests(t *testing.T) {
	r := start(t)
	id := uuid.NewString()
	for _, test := range []struct {
		name, method, path string
		body               any
		message            string // part of it
	}{
		{"not a UUID", http.MethodGet, "/teams/1", nil, ""},
		{"page out of range", http.MethodGet, "/admin/users?page=0", nil, "page: "},
		{"page too large", http.MethodGet, "/admin/users?page=9999999999", nil, "page: "},
		{"unknown value", http.MethodGet, "/catalog/versions?engine=mysql", nil, "engine: "},
		{"NUL in the query", http.MethodGet, "/admin/users?q=%00", nil, "invalid text"},
		{"no body", http.MethodPost, "/teams", nil, ""},
		{"not JSON", http.MethodPost, "/teams", "{", ""},
		{"wrong type", http.MethodPost, "/teams", `{"slug": 1, "name": "Payments"}`, "slug: "},
		{"missing property", http.MethodPost, "/teams", `{"slug": "payments"}`, "name"},
		{"unknown property", http.MethodPatch, "/teams/" + id, `{"colour": "red"}`, "colour"},
		{"not a UUID in the body", http.MethodPost, "/teams", `{"slug": "a", "name": "A", "defaultCostCenterId": "1"}`, ""},
		{"number too large", http.MethodPut, "/admin/environments/" + id, `{"sortOrder": 1e30}`, ""},
	} {
		refusal := r.refused(t, administrator, test.method, test.path, test.body, http.StatusBadRequest)
		assert.Equal(t, apigen.ErrorCodeBadRequest, refusal.Code, test.name)
		assert.Contains(t, refusal.Message, test.message, test.name)
		assert.NotContains(t, refusal.Message, "Schema:", test.name)
	}
}

func TestValidateRequests_AfterAuthentication(t *testing.T) {
	r := start(t)
	r.refused(t, "", http.MethodGet, "/teams/1", nil, http.StatusUnauthorized)
}

func TestValidateRequests_LimitsTheBody(t *testing.T) {
	r := start(t)
	body := `{"slug": "payments", "name": "` + strings.Repeat("x", maxBodyBytes) + `"}`
	refusal := r.refused(t, administrator, http.MethodPost, "/teams", body, http.StatusRequestEntityTooLarge)
	assert.Equal(t, apigen.ErrorCodeBadRequest, refusal.Code)
}

func TestIsStorable(t *testing.T) {
	assert.True(t, isStorable(url.Values{"q": {"Zoë"}}))
	assert.False(t, isStorable(url.Values{"q": {"a", "a\x00"}}))
	assert.False(t, isStorable(url.Values{"q": {"\xff"}}))
}
