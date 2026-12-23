package settings

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"sigs.k8s.io/yaml"
)

const (
	configFile      = "config.yaml"
	credentialsFile = "credentials.json"

	onlyOwner = 0o700 // of the directory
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
func (s *Store) SaveCredentials(context string, credentials Credentials) error {
	return s.editCredentials(func(all map[string]storedCredentials) { all[context] = store(credentials) })
}

// DeleteCredentials forgets the tokens for a context.
func (s *Store) DeleteCredentials(context string) error {
	return s.editCredentials(func(all map[string]storedCredentials) { delete(all, context) })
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
