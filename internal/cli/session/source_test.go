package session

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/internal/cli/settings"
	"github.com/jkratz55/nanaki/internal/secret"
)

func newStore(t *testing.T) *settings.Store {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	store, err := settings.Open()
	require.NoError(t, err)
	return store
}

func TestSource_Token_UsesWhatAnotherCommandHasStored(t *testing.T) {
	store := newStore(t)
	provider := newRefusingProvider(t)
	old := settings.Credentials{
		AccessToken: secret.New("old"), RefreshToken: secret.New("used"), Expiry: time.Now().Add(-time.Minute), ClientID: "cli", TokenURL: provider,
	}
	require.NoError(t, store.SaveCredentials("prod", old))
	source := NewSource(store, "prod", http.DefaultClient)
	require.NoError(t, source.load())

	// Meanwhile, another command renews the session, which makes our refresh token useless.
	renewed := old
	renewed.AccessToken, renewed.RefreshToken, renewed.Expiry = secret.New("new"), secret.New("next"), time.Now().Add(time.Hour)
	require.NoError(t, store.SaveCredentials("prod", renewed))
	token, err := source.Token(t.Context())
	require.NoError(t, err)
	assert.Equal(t, "new", token.Reveal())
}

func TestSource_Token_NoticesThatTheSessionIsOver(t *testing.T) {
	store := newStore(t)
	provider := newRefusingProvider(t)
	_, err := NewSource(store, "prod", http.DefaultClient).Token(t.Context())
	assert.ErrorIs(t, err, ErrNone)

	expired := settings.Credentials{AccessToken: secret.New("old"), Expiry: time.Now(), ClientID: "cli", TokenURL: provider}
	require.NoError(t, store.SaveCredentials("prod", expired))
	_, err = NewSource(store, "prod", http.DefaultClient).Token(t.Context())
	assert.ErrorIs(t, err, ErrExpired, "there is no refresh token")

	expired.RefreshToken = secret.New("used")
	require.NoError(t, store.SaveCredentials("prod", expired))
	_, err = NewSource(store, "prod", http.DefaultClient).Token(t.Context())
	assert.ErrorIs(t, err, ErrExpired)
}

func TestSource_Token_DoesNotBlameTheSessionForAnOutage(t *testing.T) {
	store := newStore(t)
	require.NoError(t, store.SaveCredentials("prod", settings.Credentials{
		AccessToken: secret.New("old"), RefreshToken: secret.New("fine"), Expiry: time.Now(), ClientID: "cli", TokenURL: "http://127.0.0.1:1/token",
	}))
	_, err := NewSource(store, "prod", http.DefaultClient).Token(t.Context())
	assert.Error(t, err)
	assert.NotErrorIs(t, err, ErrExpired)
}

// newRefusingProvider returns the address of a provider that knows no refresh token.
func newRefusingProvider(t *testing.T) string {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error": "invalid_grant"}`))
	}))
	t.Cleanup(server.Close)
	return server.URL
}
