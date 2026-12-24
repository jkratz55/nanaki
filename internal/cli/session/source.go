package session

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"

	"golang.org/x/oauth2"

	"github.com/jkratz55/nanaki/internal/cli/settings"
	"github.com/jkratz55/nanaki/internal/secret"
)

// ErrNone means that nobody is signed in.
var ErrNone = errors.New("you are not signed in")

// ErrExpired means that the user has to sign in again.
var ErrExpired = errors.New("session expired")

// earlier is how long before its end a token is replaced, so that it does not expire on its
// way to the Portal.
const earlier = 20 * time.Second

// renewalTimeout keeps an identity provider that does not answer from blocking other commands.
const renewalTimeout = 30 * time.Second

// Source returns the access token for a context, which it keeps up to date in the store.
type Source struct {
	store      *settings.Store
	context    string
	httpClient *http.Client

	mu      sync.Mutex
	current *settings.Credentials // nil before the first call
}

// NewSource returns the source for a context.
func NewSource(store *settings.Store, context string, httpClient *http.Client) *Source {
	return &Source{store: store, context: context, httpClient: httpClient}
}

// Token returns a token that is still valid for a moment. It returns ErrNone or ErrExpired
// if the user has to sign in.
func (s *Source) Token(ctx context.Context) (secret.Value, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.current == nil {
		if err := s.load(); err != nil {
			return secret.Value{}, err
		}
	}
	if isFresh(*s.current) {
		return s.current.AccessToken, nil
	}
	if err := s.refresh(ctx); err != nil {
		return secret.Value{}, err
	}
	return s.current.AccessToken, nil
}

func (s *Source) load() error {
	stored, found, err := s.store.Credentials(s.context)
	if err != nil {
		return err
	}
	if !found {
		return ErrNone
	}
	s.current = &stored
	return nil
}

// refresh gets a new access token. Many providers replace the refresh token as well, and the
// old one stops working. So only one of several commands that run at the same time may do it,
// and the others use what it has stored.
func (s *Source) refresh(ctx context.Context) error {
	return s.store.ReplaceCredentials(ctx, s.context, func(stored settings.Credentials, found bool) (settings.Credentials, error) {
		if !found { // The user has signed out in the meantime.
			return stored, ErrNone
		}
		if !isFresh(stored) {
			var err error
			if stored, err = s.renew(ctx, stored); err != nil {
				return stored, err
			}
		}
		s.current = &stored
		return stored, nil
	})
}

// renew exchanges the refresh token for new tokens.
func (s *Source) renew(ctx context.Context, used settings.Credentials) (settings.Credentials, error) {
	if used.RefreshToken.IsEmpty() {
		return used, ErrExpired
	}
	config := oauth2.Config{
		ClientID: used.ClientID, Endpoint: oauth2.Endpoint{TokenURL: used.TokenURL, AuthStyle: oauth2.AuthStyleInParams},
	}
	ctx, cancel := context.WithTimeout(context.WithValue(ctx, oauth2.HTTPClient, s.httpClient), renewalTimeout)
	defer cancel()
	token, err := config.TokenSource(ctx, &oauth2.Token{RefreshToken: used.RefreshToken.Reveal()}).Token()
	var answer *oauth2.RetrieveError
	switch {
	case errors.As(err, &answer) && answer.ErrorCode == "invalid_grant":
		return used, ErrExpired
	case errors.As(err, &answer):
		return used, fmt.Errorf("renew the session: %w", describe(err))
	case err != nil:
		return used, fmt.Errorf("renew the session: %w", err)
	}
	next := used
	next.AccessToken, next.RefreshToken, next.Expiry = secret.New(token.AccessToken), secret.New(token.RefreshToken), token.Expiry
	return next, nil
}

func isFresh(credentials settings.Credentials) bool {
	return credentials.Expiry.IsZero() || time.Until(credentials.Expiry) > earlier
}
