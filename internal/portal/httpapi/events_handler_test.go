package httpapi

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/internal/portal/auth"
	"github.com/jkratz55/nanaki/internal/portal/events"
)

const (
	resynced = `event: resync data: {"id":""}`
	ada      = "ada@example.com"
)

// streamed is an event stream that a test reads.
type streamed struct {
	messages <-chan string // each in one line; closed at the end of the stream
	header   http.Header
}

// next returns the next message that is not only there to keep the connection open.
func (s streamed) next(t *testing.T) string {
	t.Helper()
	timeout := time.After(10 * time.Second)
	for {
		select {
		case message, isOpen := <-s.messages:
			if !isOpen {
				return "the end"
			}
			if message != ": keepalive" {
				return message
			}
		case <-timeout:
			require.Fail(t, "no message")
		}
	}
}

func TestEventsHandler_Stream_OnlyWhatTheCallerMaySee(t *testing.T) {
	r := start(t)
	_, _, team := recordSome(t, r)
	address := r.url + "/api/v1/events"
	admin, member := r.follow(t, http.DefaultClient, address, administrator), r.follow(t, http.DefaultClient, address, ada)
	stranger := r.follow(t, http.DefaultClient, address, "bob@example.com")
	assert.Equal(t, "text/event-stream", admin.header.Get("Content-Type"))
	assert.Equal(t, "no-store", admin.header.Get("Cache-Control"))
	assert.Equal(t, "no", admin.header.Get("X-Accel-Buffering"))

	for _, event := range []events.Event{
		{Type: events.InstanceUpdated, ID: "theirs", TeamID: "another", ClusterID: "c"},
		{Type: events.InstanceUpdated, ID: "nobodys"},
		{Type: events.ClusterUpdated, ID: "c", ClusterID: "c", TeamID: team},
		{Type: events.InstanceUpdated, ID: "i", TeamID: team, ClusterID: "c"},
		{Type: events.ChangeRequestUpdated, ID: "r", TeamID: team},
		{Type: events.OperationUpdated, ID: "o", TeamID: team},
		{Type: events.SessionEnded, ID: "somebody"},
		{Type: "made.up", ID: "x", TeamID: team},
		{Type: events.Resync},
	} {
		r.events.Broadcast(event)
	}
	for name, test := range map[string]struct {
		stream streamed
		want   []string
	}{
		"administrator": {admin, []string{
			`event: instance.updated data: {"id":"theirs"}`, `event: instance.updated data: {"id":"nobodys"}`,
			`event: cluster.updated data: {"id":"c"}`, `event: instance.updated data: {"id":"i"}`,
			`event: change_request.updated data: {"id":"r"}`, `event: operation.updated data: {"id":"o"}`, resynced,
		}},
		"member": {member, []string{
			`event: cluster.updated data: {"id":"c"}`, `event: instance.updated data: {"id":"i"}`,
			`event: change_request.updated data: {"id":"r"}`, `event: operation.updated data: {"id":"o"}`, resynced,
		}},
		"stranger": {stranger, []string{`event: cluster.updated data: {"id":"c"}`, resynced}},
	} {
		for _, want := range test.want {
			assert.Equal(t, want, test.stream.next(t), name)
		}
	}
}

// What one replica does has to arrive at the streams of all others.
func TestEventsHandler_Stream_FromTheDatabase(t *testing.T) {
	r := start(t)
	recordSome(t, r)
	r.execute(t, `UPDATE clusters SET connected = true`)
	r.listen(t)
	browser, me := r.signIn(t)
	address := r.url + "/api/v1/events"
	page, other := r.follow(t, browser, address, ""), r.follow(t, http.DefaultClient, address, ada)

	operate(t, r, administrator, "b", object{"kind": "restart"}) // Belongs to another team.
	id := operate(t, r, administrator, "a", object{"kind": "restart"}).ID.String()
	want := `event: operation.updated data: {"id":"` + id + `"}`
	assert.Equal(t, want, page.next(t))
	assert.Equal(t, want, other.next(t))

	request, err := http.NewRequestWithContext(t.Context(), http.MethodPost, r.url+"/auth/logout", nil)
	require.NoError(t, err)
	request.Header.Set("X-Csrf-Token", *me.CsrfToken)
	response, err := browser.Do(request)
	require.NoError(t, err)
	_, _ = io.Copy(io.Discard, response.Body)
	_ = response.Body.Close()
	require.Equal(t, http.StatusOK, response.StatusCode)
	assert.Equal(t, "the end", page.next(t), "signing out ends the streams of the session at once")
	r.events.Broadcast(events.Event{Type: events.Resync})
	assert.Equal(t, resynced, other.next(t), "but no others of the same user")
}

func TestEventsHandler_Stream_FollowsTheTeams(t *testing.T) {
	r := start(t)
	_, _, team := recordSome(t, r)
	_, address := r.quick(t)
	stream := r.follow(t, http.DefaultClient, address, ada)
	mine := events.Event{Type: events.InstanceUpdated, ID: "i", TeamID: team}
	r.events.Broadcast(mine)
	assert.Equal(t, `event: instance.updated data: {"id":"i"}`, stream.next(t))

	r.execute(t, `DELETE FROM team_members`)
	assert.Equal(t, resynced, stream.next(t), "what she has on her screen is not hers any more")
	r.events.Broadcast(mine)
	r.execute(t, `UPDATE users SET is_admin = true WHERE email = 'ada@example.com'`)
	assert.Equal(t, resynced, stream.next(t), "without what happened before")
	r.events.Broadcast(events.Event{Type: events.InstanceUpdated, ID: "nobodys"})
	assert.Equal(t, `event: instance.updated data: {"id":"nobodys"}`, stream.next(t))
}

func TestEventsHandler_Stream_EndsWithTheSession(t *testing.T) {
	r := start(t)
	browser, _ := r.signIn(t)
	handler, address := r.quick(t)
	stream := r.follow(t, browser, address, "")
	assert.Equal(t, 1, int(testutil.ToFloat64(handler.subscribers)))
	assert.Equal(t, ": keepalive", <-stream.messages)
	r.execute(t, `DELETE FROM sessions`)
	assert.Equal(t, "the end", stream.next(t))
	assert.Eventually(t, func() bool { return testutil.ToFloat64(handler.subscribers) == 0 }, 5*time.Second, 5*time.Millisecond)

	// That somebody has signed out can have been missed together with other events.
	browser, _ = r.signIn(t)
	handler.keepalive = time.Hour
	stream = r.follow(t, browser, address, "")
	r.execute(t, `DELETE FROM sessions`)
	r.events.Broadcast(events.Event{Type: events.Resync})
	assert.Equal(t, "the end", stream.next(t))
}

func TestEventsHandler_Stream_EndsWhenAccessCannotBeChecked(t *testing.T) {
	r := start(t)
	_, address := r.quick(t)
	stream := r.follow(t, http.DefaultClient, address, ada)
	r.execute(t, `ALTER TABLE team_members RENAME TO gone`)
	assert.Equal(t, "the end", stream.next(t))
}

func TestEventsHandler_Stream_EndsWithTheServer(t *testing.T) {
	r := start(t)
	stream := r.follow(t, http.DefaultClient, r.url+"/api/v1/events", ada)
	began := time.Now()
	r.stop()
	assert.Less(t, time.Since(began), drainTimeout/2)
	assert.Equal(t, "the end", stream.next(t))
}

func TestEventsHandler_Stream_DropsClientsThatDoNotRead(t *testing.T) {
	r := start(t)
	handler, address := r.quick(t)
	handler.writeTimeout = 100 * time.Millisecond
	request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, address, nil)
	require.NoError(t, err)
	request.Header.Set("Authorization", "Bearer "+r.token(administrator))
	response, err := http.DefaultClient.Do(request)
	require.NoError(t, err)
	defer func() { _ = response.Body.Close() }()
	require.Equal(t, 1, int(testutil.ToFloat64(handler.subscribers)))

	// More than all buffers on the way can hold.
	r.events.Broadcast(events.Event{Type: events.InstanceUpdated, ID: strings.Repeat("x", 32<<20)})
	assert.Eventually(t, func() bool { return testutil.ToFloat64(handler.subscribers) == 0 }, 10*time.Second, 10*time.Millisecond)
}

// It has missed events, even if it has accepted all that it got.
func TestEventsHandler_Forward_EndsWhenTheClientHasFallenBehind(t *testing.T) {
	handler := &eventsHandler{keepalive: time.Hour, stopping: make(chan struct{})}
	subscription := events.NewBroker().Subscribe()
	subscription.Close() // As the broker does it then.
	err := handler.forward(httptest.NewRequest(http.MethodGet, "/", nil), auth.Caller{}, subscription, nil)
	assert.ErrorContains(t, err, "too slow")
}
