package bitbucketdc

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/jkratz55/nanaki/internal/secret"
)

// Errors of ParseWebhook.
var (
	ErrInvalidSignature = errors.New("the signature of the webhook is missing or wrong")
	ErrMalformedWebhook = errors.New("the webhook is malformed")
)

const (
	eventPing = "diagnostics:ping"
	eventPush = "repo:refs_changed"
)

// pullRequestEvents are those that can let a change request proceed.
var pullRequestEvents = []string{
	"pr:merged", "pr:declined", "pr:deleted", "pr:from_ref_updated", "pr:reviewer:approved", "pr:reviewer:unapproved",
	"pr:reviewer:needs_work", "pr:reviewer:changes_requested", // Two names for the same.
}

// Webhook is what a request from Bitbucket says. All fields are empty if it is about
// something that does not matter here.
type Webhook struct {
	// Verified is false for the request that an administrator sends to test the
	// connection, which Bitbucket does not sign. It says nothing.
	Verified      bool
	PullRequestID int64    // the pull request that has changed
	Branches      []string // those that have moved
}

// ParseWebhook checks that a request comes from somebody who knows the secret, and reads
// it.
func ParseWebhook(header http.Header, body []byte, key secret.Value) (Webhook, error) {
	event, signature := header.Get("X-Event-Key"), header.Get("X-Hub-Signature")
	if event == eventPing && signature == "" {
		return Webhook{}, nil
	}
	if !isSignedBy(key, signature, body) {
		return Webhook{}, ErrInvalidSignature
	}
	webhook := Webhook{Verified: true}
	isPull := slices.Contains(pullRequestEvents, event)
	if !isPull && event != eventPush {
		return webhook, nil
	}
	var content struct {
		PullRequest struct {
			ID int64 `json:"id"`
		} `json:"pullRequest"`
		Changes []struct {
			Ref struct {
				ID string `json:"id"`
			} `json:"ref"`
		} `json:"changes"`
	}
	if err := json.Unmarshal(body, &content); err != nil {
		return Webhook{}, fmt.Errorf("%w: %w", ErrMalformedWebhook, err)
	}
	if isPull {
		webhook.PullRequestID = content.PullRequest.ID
		return webhook, nil
	}
	for _, change := range content.Changes {
		if branch, isBranch := strings.CutPrefix(change.Ref.ID, branchRefs); isBranch {
			webhook.Branches = append(webhook.Branches, branch)
		}
	}
	return webhook, nil
}

func isSignedBy(key secret.Value, signature string, body []byte) bool {
	encoded, isSHA256 := strings.CutPrefix(signature, "sha256=")
	received, err := hex.DecodeString(encoded)
	if key.IsEmpty() || !isSHA256 || err != nil {
		return false
	}
	expected := hmac.New(sha256.New, []byte(key.Reveal()))
	expected.Write(body)
	return hmac.Equal(received, expected.Sum(nil))
}
