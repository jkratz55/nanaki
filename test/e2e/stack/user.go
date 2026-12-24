package stack

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/jkratz55/nanaki/internal/cli/portal"
	"github.com/jkratz55/nanaki/internal/cli/session"
)

const webURL = "http://" + webAddress

// User is somebody who has signed in, in the same way as with the command line client.
type User struct {
	*portal.Client

	tokens *session.Source
	http   *http.Client
}

// Call calls a part of the API that the command line client does not know, such as that for
// administrators. The path is below /api/v1. The answer is stored in target, unless that is nil.
func (u *User) Call(ctx context.Context, method, path string, body, target any) error {
	response, err := u.request(ctx, u.http, method, "/api/v1"+path, "", body)
	if err != nil {
		return err
	}
	answer, err := portal.Read[json.RawMessage](response, nil)
	if err != nil || target == nil {
		return err
	}
	return json.Unmarshal(answer.Raw, target)
}

// Replace changes something that has an ETag, as long as nobody else has changed it.
func (u *User) Replace(ctx context.Context, path, etag string, body any) error {
	response, err := u.request(ctx, u.http, http.MethodPut, "/api/v1"+path, etag, body)
	if err != nil {
		return err
	}
	_, err = portal.Read[json.RawMessage](response, nil)
	return err
}

// ActOnGitHost does what somebody does on the page of a pull request: approve, decline or
// merge it.
func (u *User) ActOnGitHost(ctx context.Context, pullRequest int64, action string) error {
	response, err := u.request(ctx, u.http, http.MethodPost, fmt.Sprintf("/dev/pull-requests/%d/%s?user=admin@example.com", pullRequest, action), "", nil)
	if err != nil {
		return err
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode != http.StatusNoContent {
		return fmt.Errorf("%s pull request %d: %s", action, pullRequest, response.Status)
	}
	return nil
}

// Events opens a stream of events and passes on the names of their types until the stream ends.
func (u *User) Events(ctx context.Context) (<-chan string, error) {
	response, err := u.request(ctx, &http.Client{}, http.MethodGet, "/api/v1/events", "", nil) // without a time limit
	if err != nil {
		return nil, err
	}
	if response.StatusCode != http.StatusOK {
		_ = response.Body.Close()
		return nil, fmt.Errorf("open the stream of events: %s", response.Status)
	}
	types := make(chan string, 1000)
	go func() {
		defer close(types)
		defer func() { _ = response.Body.Close() }()
		for lines := bufio.NewScanner(response.Body); lines.Scan(); {
			if name, isType := strings.CutPrefix(lines.Text(), "event: "); isType {
				types <- name
			}
		}
	}()
	return types, nil
}

func (u *User) request(ctx context.Context, client *http.Client, method, path, etag string, body any) (*http.Response, error) {
	var content io.Reader = http.NoBody
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		content = bytes.NewReader(encoded)
	}
	request, err := http.NewRequestWithContext(ctx, method, webURL+path, content)
	if err != nil {
		return nil, err
	}
	token, err := u.tokens.Token(ctx)
	if err != nil {
		return nil, err
	}
	request.Header.Set("Authorization", "Bearer "+token.Reveal())
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	if etag != "" {
		request.Header.Set("If-Match", etag)
	}
	return client.Do(request)
}
