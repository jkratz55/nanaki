package session

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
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

// Commands of a script may run at the same time, and the provider accepts a refresh token only
// once.
func TestSource_Token_RenewsOnceForParallelCommands(t *testing.T) {
	store := newStore(t)
	provider, renewals := newRotatingProvider(t)
	require.NoError(t, store.SaveCredentials(t.Context(), "prod", settings.Credentials{
		AccessToken: secret.New("old"), RefreshToken: secret.New("refresh-0"), Expiry: time.Now().Add(-time.Minute), ClientID: "cli", TokenURL: provider,
	}))
	var commands sync.WaitGroup
	for range 8 {
		source := NewSource(store, "prod", http.DefaultClient) // Each command has its own.
		require.NoError(t, source.load())
		commands.Go(func() {
			token, err := source.Token(t.Context())
			assert.NoError(t, err)
			assert.Equal(t, "access-1", token.Reveal())
		})
	}
	commands.Wait()
	assert.EqualValues(t, 1, renewals.Load())
	stored, _, err := store.Credentials("prod")
	require.NoError(t, err)
	assert.Equal(t, "refresh-1", stored.RefreshToken.Reveal())
}

func TestSource_Token_DoesNotUndoALogout(t *testing.T) {
	store := newStore(t)
	provider, renewals := newRotatingProvider(t)
	require.NoError(t, store.SaveCredentials(t.Context(), "prod", settings.Credentials{
		AccessToken: secret.New("old"), RefreshToken: secret.New("refresh-0"), Expiry: time.Now(), ClientID: "cli", TokenURL: provider,
	}))
	source := NewSource(store, "prod", http.DefaultClient)
	require.NoError(t, source.load())
	require.NoError(t, store.DeleteCredentials(t.Context(), "prod"))
	_, err := source.Token(t.Context())
	require.ErrorIs(t, err, ErrNone)
	assert.Zero(t, renewals.Load())
}

func TestSource_Token_NoticesThatTheSessionIsOver(t *testing.T) {
	store := newStore(t)
	provider := newRefusingProvider(t)
	_, err := NewSource(store, "prod", http.DefaultClient).Token(t.Context())
	assert.ErrorIs(t, err, ErrNone)

	expired := settings.Credentials{AccessToken: secret.New("old"), Expiry: time.Now(), ClientID: "cli", TokenURL: provider}
	require.NoError(t, store.SaveCredentials(t.Context(), "prod", expired))
	_, err = NewSource(store, "prod", http.DefaultClient).Token(t.Context())
	assert.ErrorIs(t, err, ErrExpired, "there is no refresh token")

	expired.RefreshToken = secret.New("used")
	require.NoError(t, store.SaveCredentials(t.Context(), "prod", expired))
	_, err = NewSource(store, "prod", http.DefaultClient).Token(t.Context())
	assert.ErrorIs(t, err, ErrExpired)
}

func TestSource_Token_DoesNotBlameTheSessionForAnOutage(t *testing.T) {
	store := newStore(t)
	require.NoError(t, store.SaveCredentials(t.Context(), "prod", settings.Credentials{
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

// newRotatingProvider returns the address of a provider that replaces refresh tokens, and how
// often it has done that. The first one is refresh-0.
func newRotatingProvider(t *testing.T) (address string, renewals *atomic.Int64) {
	t.Helper()
	renewals = new(atomic.Int64)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		used := renewals.Load()
		if r.FormValue("refresh_token") != fmt.Sprintf("refresh-%d", used) || !renewals.CompareAndSwap(used, used+1) {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error": "invalid_grant"}`))
			return
		}
		time.Sleep(100 * time.Millisecond) // Long enough for the others to come.
		_, _ = fmt.Fprintf(w, `{"access_token": "access-%d", "refresh_token": "refresh-%d", "token_type": "Bearer", "expires_in": 3600}`, used+1, used+1)
	}))
	t.Cleanup(server.Close)
	return server.URL, renewals
}
