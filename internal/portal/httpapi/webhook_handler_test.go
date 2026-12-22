package httpapi

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/internal/portal/config"
	"github.com/jkratz55/nanaki/internal/secret"
)

const webhookKey = "w3bhook"

func withWebhooks(settings *config.Config) {
	settings.GitOps.Bitbucket.WebhookSecret = secret.New(webhookKey)
}

// deliver sends a webhook and returns the status of the answer. An empty key leaves out
// the signature.
func deliver(t *testing.T, r running, key, event, body string) int {
	t.Helper()
	request, err := http.NewRequestWithContext(t.Context(), http.MethodPost, r.url+webhookPath, strings.NewReader(body))
	require.NoError(t, err)
	request.Header.Set("X-Event-Key", event)
	if key != "" {
		signature := hmac.New(sha256.New, []byte(key))
		signature.Write([]byte(body))
		request.Header.Set("X-Hub-Signature", "sha256="+hex.EncodeToString(signature.Sum(nil)))
	}
	response, err := http.DefaultClient.Do(request)
	require.NoError(t, err)
	defer func() { _ = response.Body.Close() }()
	return response.StatusCode
}

func webhookFixture(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile("../../../test/fixtures/bitbucket/" + name)
	require.NoError(t, err)
	return string(data)
}

// listen returns a function that waits for the notifications sent so far.
func listen(t *testing.T, r running) (channels func() []string) {
	t.Helper()
	connection, err := r.store.Connect(t.Context())
	require.NoError(t, err)
	t.Cleanup(func() { _ = connection.Close(context.WithoutCancel(t.Context())) })
	_, err = connection.Exec(t.Context(), `LISTEN nanaki_changes; LISTEN nanaki_fleet; LISTEN test_end`)
	require.NoError(t, err)
	return func() []string {
		r.execute(t, `NOTIFY test_end`)
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		var found []string
		for {
			notification, err := connection.WaitForNotification(ctx)
			require.NoError(t, err)
			if notification.Channel == "test_end" {
				return found
			}
			found = append(found, notification.Channel)
		}
	}
}

// value returns the only value that a query finds.
func value[T any](t *testing.T, r running, query string) T {
	t.Helper()
	connection, err := r.store.Connect(t.Context())
	require.NoError(t, err)
	defer func() { _ = connection.Close(t.Context()) }()
	rows, err := connection.Query(t.Context(), query)
	require.NoError(t, err)
	found, err := pgx.CollectExactlyOneRow(rows, pgx.RowTo[T])
	require.NoError(t, err)
	return found
}

const webhookCount = `SELECT count(last_webhook_at) FROM git_state`

func TestWebhookHandler_PullRequest(t *testing.T) {
	r := startWith(t, withWebhooks)
	r.execute(t, `INSERT INTO clusters (id, name, display_name) VALUES ('00000000-0000-0000-0000-000000000001', 'east', 'East');
		INSERT INTO instances (id, cluster_id, namespace, name, engine, resource_kind, managed, status, version, team_source)
		SELECT ('00000000-0000-0000-0000-00000000000' || n)::uuid, '00000000-0000-0000-0000-000000000001', 'redis', 'orders-' || n, 'redis',
			'redis_instance', true, 'requested', '8.0.0', 'spec' FROM generate_series(1, 3) AS n;
		INSERT INTO change_requests (id, instance_id, type, status, merge_policy, pr_id, next_attempt_at) VALUES
			(gen_random_uuid(), '00000000-0000-0000-0000-000000000001', 'update', 'awaiting_approval', 'approval', 412, now() + interval '1 hour'),
			(gen_random_uuid(), '00000000-0000-0000-0000-000000000002', 'update', 'awaiting_approval', 'approval', 413, now() + interval '1 hour'),
			(gen_random_uuid(), '00000000-0000-0000-0000-000000000003', 'update', 'declined', 'approval', 414, now() + interval '1 hour')`)
	notified := listen(t, r)
	body := webhookFixture(t, "webhook-pr-reviewer-approved.json")

	assert.Equal(t, http.StatusOK, deliver(t, r, webhookKey, "pr:reviewer:approved", body))
	assert.Equal(t, []string{"nanaki_changes"}, notified())
	assert.Equal(t, int64(412), value[int64](t, r, `SELECT pr_id FROM change_requests WHERE next_attempt_at <= now()`))
	assert.Equal(t, 1, value[int](t, r, webhookCount))

	for _, other := range []string{"414", "999"} {
		assert.Equal(t, http.StatusOK, deliver(t, r, webhookKey, "pr:declined", strings.Replace(body, "412", other, 1)))
	}
	assert.Empty(t, notified(), "one is finished, and the other is not Nanaki's")
}

func TestWebhookHandler_Push(t *testing.T) {
	pushed := webhookFixture(t, "webhook-repo-refs-changed.json") // To main.
	for name, test := range map[string]struct {
		branch, pushedTo string
		want             []string
	}{
		"to the configured branch":          {"main", "main", []string{"nanaki_fleet"}},
		"to another branch":                 {"trunk", "main", nil},
		"to what may be the default branch": {"", "main", []string{"nanaki_fleet"}},
		"to the branch of a change request": {"", "nanaki/0195f2c4", nil},
	} {
		t.Run(name, func(t *testing.T) {
			r := startWith(t, func(settings *config.Config) {
				withWebhooks(settings)
				settings.GitOps.Branch = test.branch
			})
			notified := listen(t, r)
			body := strings.ReplaceAll(pushed, "refs/heads/main", "refs/heads/"+test.pushedTo)
			assert.Equal(t, http.StatusOK, deliver(t, r, webhookKey, "repo:refs_changed", body))
			assert.Equal(t, test.want, notified())
		})
	}
}

func TestWebhookHandler_RefusesWhatIsNotFromBitbucket(t *testing.T) {
	r := startWith(t, withWebhooks)
	notified := listen(t, r)
	pushed := webhookFixture(t, "webhook-repo-refs-changed.json")
	assert.Equal(t, http.StatusUnauthorized, deliver(t, r, "", "repo:refs_changed", pushed))
	assert.Equal(t, http.StatusUnauthorized, deliver(t, r, "guessed", "repo:refs_changed", pushed))
	assert.Equal(t, http.StatusBadRequest, deliver(t, r, webhookKey, "repo:refs_changed", "{"))
	assert.Equal(t, http.StatusRequestEntityTooLarge, deliver(t, r, webhookKey, "repo:refs_changed", strings.Repeat(" ", maxBodyBytes+1)))
	assert.Equal(t, http.StatusOK, deliver(t, r, "", "diagnostics:ping", `{"test": true}`))
	assert.Empty(t, notified())
	assert.Equal(t, 0, value[int](t, r, webhookCount), "none of these counts as a delivery")
}

func TestWebhookHandler_IsOffByDefault(t *testing.T) {
	r := start(t)
	assert.Equal(t, http.StatusNotFound, deliver(t, r, webhookKey, "repo:refs_changed", "{}"))
	r = startWith(t, func(settings *config.Config) {
		withWebhooks(settings)
		settings.GitOps.Provider = config.GitProviderLocal
	})
	assert.Equal(t, http.StatusNotFound, deliver(t, r, webhookKey, "repo:refs_changed", "{}"))
}
