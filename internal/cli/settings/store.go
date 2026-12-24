package settings

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/gofrs/flock"
	"sigs.k8s.io/yaml"
)

const (
	configFile      = "config.yaml"
	credentialsFile = "credentials.json"
	// lockFile is locked by whoever changes the credentials. It stays: deleting it would let two
	// commands lock two different files.
	lockFile = "credentials.lock"

	onlyOwner = 0o700 // of the directory
)

const (
	// lockTimeout is longer than any other command needs, even to renew a session.
	lockTimeout = 45 * time.Second
	lockRetry   = 50 * time.Millisecond
)

// Store reads and writes the files.
type Store struct {
	directory string
}

// Open returns the store of the current user: $XDG_CONFIG_HOME/nanaki, or
// ~/.config/nanaki. Nothing has to exist yet.
func Open() (*Store, error) {
	base := os.Getenv("XDG_CONFIG_HOME")
	if !filepath.IsAbs(base) { // The XDG specification says to ignore these.
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, fmt.Errorf("find the home directory: %w", err)
		}
		base = filepath.Join(home, ".config")
	}
	return &Store{directory: filepath.Join(base, "nanaki")}, nil
}

// Config returns the contexts. There are none before the first login.
func (s *Store) Config() (Config, error) {
	var config Config
	content, err := s.read(configFile)
	if err != nil || content == nil {
		return config, err
	}
	if err := yaml.UnmarshalStrict(content, &config); err != nil {
		return Config{}, fmt.Errorf("read %s: %w", filepath.Join(s.directory, configFile), err)
	}
	return config, nil
}

// SaveConfig replaces the contexts.
func (s *Store) SaveConfig(config Config) error {
	content, err := yaml.Marshal(config)
	if err != nil {
		return fmt.Errorf("encode the contexts: %w", err)
	}
	return s.write(configFile, content)
}

// Credentials returns the tokens for a context, or false if there are none.
func (s *Store) Credentials(context string) (Credentials, bool, error) {
	all, err := s.allCredentials()
	if err != nil {
		return Credentials{}, false, err
	}
	stored, found := all[context]
	return stored.credentials(), found, nil
}

// SaveCredentials replaces the tokens for a context.
func (s *Store) SaveCredentials(ctx context.Context, name string, credentials Credentials) error {
	return s.changeCredentials(ctx, func(all map[string]storedCredentials) { all[name] = store(credentials) })
}

// DeleteCredentials forgets the tokens for a context.
func (s *Store) DeleteCredentials(ctx context.Context, name string) error {
	return s.changeCredentials(ctx, func(all map[string]storedCredentials) { delete(all, name) })
}

// ReplaceCredentials replaces the tokens for a context with what replace makes of those that
// are stored at that time; found is false if there are none. No other command can change them
// in the meantime.
func (s *Store) ReplaceCredentials(
	ctx context.Context, name string, replace func(stored Credentials, found bool) (Credentials, error),
) error {
	unlock, err := s.lock(ctx)
	if err != nil {
		return err
	}
	defer unlock()
	stored, found, err := s.Credentials(name)
	if err != nil {
		return err
	}
	next, err := replace(stored, found)
	if err != nil {
		return err
	}
	return s.editCredentials(func(all map[string]storedCredentials) { all[name] = store(next) })
}

func (s *Store) changeCredentials(ctx context.Context, edit func(all map[string]storedCredentials)) error {
	unlock, err := s.lock(ctx)
	if err != nil {
		return err
	}
	defer unlock()
	return s.editCredentials(edit)
}

// lock waits until no other command changes the credentials. The operating system releases the
// lock of a command that is killed.
func (s *Store) lock(ctx context.Context) (unlock func(), err error) {
	if err := os.MkdirAll(s.directory, onlyOwner); err != nil {
		return nil, fmt.Errorf("save the settings: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, lockTimeout)
	defer cancel()
	path := filepath.Join(s.directory, lockFile)
	lock := flock.New(path, flock.SetPermissions(0o600))
	if _, err := lock.TryLockContext(ctx, lockRetry); err != nil {
		return nil, fmt.Errorf("another command seems to be renewing the session (%s is locked): %w", path, err)
	}
	return func() { _ = lock.Close() }, nil
}

func (s *Store) allCredentials() (map[string]storedCredentials, error) {
	all := map[string]storedCredentials{}
	content, err := s.read(credentialsFile)
	if err != nil || content == nil {
		return all, err
	}
	if err := json.Unmarshal(content, &all); err != nil {
		// The cause may quote the content.
		return nil, fmt.Errorf("%s cannot be read: delete it and sign in again", filepath.Join(s.directory, credentialsFile))
	}
	return all, nil
}

// editCredentials is for those who have the lock.
func (s *Store) editCredentials(edit func(all map[string]storedCredentials)) error {
	all, err := s.allCredentials()
	if err != nil {
		return err
	}
	edit(all)
	content, err := json.MarshalIndent(all, "", "  ") //nolint:gosec // They have to be kept somewhere; only the owner can read the file.
	if err != nil {
		return errors.New("the tokens cannot be encoded")
	}
	return s.write(credentialsFile, content)
}

// read returns nil if there is no such file.
func (s *Store) read(name string) ([]byte, error) {
	content, err := os.ReadFile(filepath.Join(s.directory, name)) //nolint:gosec // It belongs to the user who runs this.
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read the settings: %w", err)
	}
	return content, nil
}

// write replaces a file in one go, so that whoever reads it at the same time sees either the
// old content or the new one.
func (s *Store) write(name string, content []byte) error {
	if err := os.MkdirAll(s.directory, onlyOwner); err != nil {
		return fmt.Errorf("save the settings: %w", err)
	}
	draft, err := os.CreateTemp(s.directory, name+".*") // Only its owner can read it.
	if err != nil {
		return fmt.Errorf("save the settings: %w", err)
	}
	defer func() { _ = os.Remove(draft.Name()) }() // Gone already if all goes well.
	_, err = draft.Write(content)
	if err := errors.Join(err, draft.Close()); err != nil {
		return fmt.Errorf("save the settings: %w", err)
	}
	if err := os.Rename(draft.Name(), filepath.Join(s.directory, name)); err != nil {
		return fmt.Errorf("save the settings: %w", err)
	}
	return nil
}
