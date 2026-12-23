package settings

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/internal/secret"
)

func open(t *testing.T) (*Store, string) {
	t.Helper()
	base := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", base)
	store, err := Open()
	require.NoError(t, err)
	return store, filepath.Join(base, "nanaki")
}

func TestOpen_IgnoresARelativeDirectory(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", "somewhere")
	t.Setenv("HOME", "/home/dev")
	store, err := Open()
	require.NoError(t, err)
	assert.Equal(t, "/home/dev/.config/nanaki", store.directory)
}

func TestStore_BeginsEmpty(t *testing.T) {
	store, directory := open(t)
	config, err := store.Config()
	assert.NoError(t, err)
	assert.Empty(t, config)
	_, found, err := store.Credentials("prod")
	assert.NoError(t, err)
	assert.False(t, found)
	assert.NoDirExists(t, directory, "reading creates nothing")
}

func TestStore_KeepsWhatItIsGiven(t *testing.T) {
	store, directory := open(t)
	config := Config{}.With(Context{Name: "prod", Server: "https://a"}).With(Context{Name: "test", Server: "https://b"})
	require.NoError(t, store.SaveConfig(config))
	read, err := store.Config()
	assert.NoError(t, err)
	assert.Equal(t, config, read)

	credentials := Credentials{
		AccessToken: secret.New("access"), RefreshToken: secret.New("refresh"), Expiry: time.Date(2026, 7, 30, 12, 0, 0, 0, time.UTC),
		ClientID: "cli", TokenURL: "https://c/token", RevocationURL: "https://c/revoke",
	}
	require.NoError(t, os.WriteFile(filepath.Join(directory, "credentials.json"), []byte("{}"), 0o644)) //nolint:gosec // On purpose.
	require.NoError(t, store.SaveCredentials("prod", credentials))
	require.NoError(t, store.SaveCredentials("test", Credentials{AccessToken: secret.New("other")}))
	got, found, err := store.Credentials("prod")
	assert.NoError(t, err)
	assert.True(t, found)
	assert.Equal(t, "access", got.AccessToken.Reveal())
	assert.Equal(t, "refresh", got.RefreshToken.Reveal())
	assert.Equal(t, credentials.Expiry, got.Expiry)
	about, err := os.Stat(filepath.Join(directory, "credentials.json"))
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), about.Mode().Perm(), "even if others could read it before")

	require.NoError(t, store.DeleteCredentials("prod"))
	_, found, err = store.Credentials("prod")
	assert.NoError(t, err)
	assert.False(t, found)
	_, found, _ = store.Credentials("test")
	assert.True(t, found)
}

func TestStore_DoesNotQuoteWhatItCannotRead(t *testing.T) {
	store, directory := open(t)
	require.NoError(t, store.SaveConfig(Config{}))
	require.NoError(t, os.WriteFile(filepath.Join(directory, "credentials.json"), []byte(`{"prod": s3cret`), 0o600))
	_, _, err := store.Credentials("prod")
	assert.ErrorContains(t, err, "sign in again")
	assert.NotContains(t, err.Error(), "s3cret")
}
