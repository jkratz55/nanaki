package bitbucketdc

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/internal/secret"
)

const webhookKey = "It's a Secret to Everybody"

func signed(event string, body []byte) http.Header {
	signature := hmac.New(sha256.New, []byte(webhookKey))
	signature.Write(body)
	return http.Header{"X-Event-Key": {event}, "X-Hub-Signature": {"sha256=" + hex.EncodeToString(signature.Sum(nil))}}
}

func TestParseWebhook(t *testing.T) {
	approved, pushed := fixture(t, "webhook-pr-reviewer-approved.json"), fixture(t, "webhook-repo-refs-changed.json")
	for _, test := range []struct {
		event string
		body  []byte
		want  Webhook
	}{
		{"pr:reviewer:approved", approved, Webhook{Verified: true, PullRequestID: 412}},
		{"pr:reviewer:changes_requested", approved, Webhook{Verified: true, PullRequestID: 412}},
		{"pr:comment:added", approved, Webhook{Verified: true}}, // The Portal comments too.
		{"repo:refs_changed", pushed, Webhook{Verified: true, Branches: []string{"main"}}},
		{"repo:modified", []byte("not even JSON"), Webhook{Verified: true}},
		{"diagnostics:ping", []byte(`{"test":true}`), Webhook{Verified: true}},
	} {
		got, err := ParseWebhook(signed(test.event, test.body), test.body, secret.New(webhookKey))
		require.NoError(t, err, test.event)
		assert.Equal(t, test.want, got, test.event)
	}
	_, err := ParseWebhook(signed("pr:merged", []byte("{")), []byte("{"), secret.New(webhookKey))
	assert.ErrorIs(t, err, ErrMalformedWebhook)
}

func TestParseWebhook_Signature(t *testing.T) {
	// Computed with openssl.
	body := []byte("Hello World!")
	header := http.Header{"X-Hub-Signature": {"sha256=a4771c39fbe90f317c7824e83ddef3caae9cb3d976c214ace1f2937e133263c9"}}
	_, err := ParseWebhook(header, body, secret.New(webhookKey))
	require.NoError(t, err)

	valid := signed("pr:merged", body).Get("X-Hub-Signature")
	for name, signature := range map[string]string{
		"missing": "", "of something else": signed("pr:merged", []byte("other")).Get("X-Hub-Signature"),
		"without algorithm": valid[len("sha256="):], "other algorithm": "sha1=" + valid[len("sha256="):], "cut off": valid[:20],
		"not hexadecimal": "sha256=xyz", "empty": "sha256=",
	} {
		for _, event := range []string{"pr:merged", "diagnostics:ping"} {
			got, err := ParseWebhook(http.Header{"X-Event-Key": {event}, "X-Hub-Signature": {signature}}, body, secret.New(webhookKey))
			if event == "diagnostics:ping" && signature == "" {
				require.NoError(t, err)
				assert.Equal(t, Webhook{}, got, "Bitbucket does not sign it, so it proves nothing")
				continue
			}
			require.ErrorIs(t, err, ErrInvalidSignature, "%s, %s", event, name)
		}
	}
	unkeyed := hmac.New(sha256.New, nil)
	unkeyed.Write(body)
	header.Set("X-Hub-Signature", "sha256="+hex.EncodeToString(unkeyed.Sum(nil)))
	_, err = ParseWebhook(header, body, secret.Value{})
	assert.ErrorIs(t, err, ErrInvalidSignature, "without a secret, nothing is valid")
}
