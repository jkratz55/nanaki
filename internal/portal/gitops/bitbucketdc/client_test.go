package bitbucketdc

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace/noop"
	"go.uber.org/zap/zaptest"

	"github.com/jkratz55/nanaki/internal/portal/gitops"
	"github.com/jkratz55/nanaki/internal/secret"
	"github.com/jkratz55/nanaki/internal/testutil/secrettest"
)

const (
	changeBranch = "nanaki/0195f2c4-79ff-7d21-8a44-51b7e0c3d210"
	pullURL      = "https://bitbucket.example.com/projects/OPS/repos/fleet/pull-requests/412"
	firstHead    = "7e48f426f0a6e20f263d9254b2a5e8f1b0b0d5a1"
	mergeCommit  = "c028a9f1c8e5b0f5c3b8d53a9f7fbd2a53c0e6b2"
)

// openPull is what pull-request.json describes.
var openPull = gitops.PullRequest{
	ID: 412, Version: 3, State: gitops.PullRequestOpen, URL: pullURL, Head: firstHead,
	Approvers: []gitops.Reviewer{
		{Slug: "ada.lovelace_example.com", Email: "ada.lovelace@example.com"}, {Slug: "ken", Email: "ken@example.com"},
	},
	NeedsWork: []gitops.Reviewer{{Slug: "linus", Email: "linus@example.com"}},
}

// fixture returns a file from test/fixtures/bitbucket. They follow the documentation of
// Bitbucket; none was recorded.
func fixture(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("../../../../test/fixtures/bitbucket", name))
	require.NoError(t, err)
	return data
}

// reply is what a fakeBitbucket answers to one request.
type reply struct {
	status  int
	fixture string // name of a file; empty means an empty object
	header  http.Header
}

// fakeBitbucket answers requests in order, and remembers them.
type fakeBitbucket struct {
	t        *testing.T
	replies  []reply
	received []string // method, path and query
	bodies   []string
	at       []time.Time
}

// RoundTrip lets the fake take the place of the network, for tests with a fake time.
func (f *fakeBitbucket) RoundTrip(request *http.Request) (*http.Response, error) {
	recorder := httptest.NewRecorder()
	request.RequestURI = request.URL.RequestURI()
	f.ServeHTTP(recorder, request)
	return recorder.Result(), nil
}

func (f *fakeBitbucket) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	assert.NoError(f.t, err)
	assert.Equal(f.t, "Bearer t0ken", r.Header.Get("Authorization"))
	if len(body) > 0 {
		assert.Equal(f.t, "application/json", r.Header.Get("Content-Type"))
	}
	path, isRepository := strings.CutPrefix(r.RequestURI, "/context/rest/api/latest/projects/OPS/repos/fleet")
	assert.True(f.t, isRepository, r.RequestURI)
	f.received = append(f.received, r.Method+" "+path)
	f.bodies = append(f.bodies, string(body))
	f.at = append(f.at, time.Now())
	if !assert.NotEmpty(f.t, f.replies, "unexpected request: %s", r.RequestURI) {
		w.WriteHeader(http.StatusTeapot)
		return
	}
	next := f.replies[0]
	f.replies = f.replies[1:]
	for key, values := range next.header {
		w.Header()[key] = values
	}
	w.WriteHeader(next.status)
	if next.status == http.StatusNoContent {
		return
	}
	content := []byte("{}")
	if next.fixture != "" {
		content = fixture(f.t, next.fixture)
	}
	_, _ = w.Write(content)
}

var testOptions = Options{
	BaseURL: "http://bitbucket.example.com/context/", ProjectKey: "OPS", RepositorySlug: "fleet",
	Token: secret.New("t0ken"), Branch: "main", RequestsPerSecond: 1000,
}

// newTestClient returns a client of a fake that sends the replies.
func newTestClient(t *testing.T, change func(*Options), replies ...reply) (*Client, *fakeBitbucket) {
	t.Helper()
	fake := &fakeBitbucket{t: t, replies: replies}
	options := testOptions
	if change != nil {
		change(&options)
	}
	return NewClient(options, &http.Client{Transport: fake}, noop.NewTracerProvider().Tracer(""), prometheus.NewRegistry(), zaptest.NewLogger(t)), fake
}

func TestClient_Open(t *testing.T) {
	fake := &fakeBitbucket{t: t, replies: []reply{{status: http.StatusCreated, fixture: "pull-request.json"}}}
	server := httptest.NewServer(fake) // Once over a real connection.
	defer server.Close()
	options := testOptions
	options.BaseURL = server.URL + "/context"
	client := NewClient(options, server.Client(), noop.NewTracerProvider().Tracer(""), prometheus.NewRegistry(), zaptest.NewLogger(t))
	opened, err := client.Open(t.Context(), gitops.OpenRequest{
		Branch: changeBranch, Title: "nanaki: update", Description: "why", Reviewers: []string{"ada.lovelace@example.com"},
	})
	require.NoError(t, err)
	assert.Equal(t, openPull, opened)
	assert.Equal(t, []string{"POST /pull-requests"}, fake.received)
	assert.JSONEq(t, `{
		"title": "nanaki: update", "description": "why",
		"fromRef": {"id": "refs/heads/`+changeBranch+`", "repository": {"slug": "fleet", "project": {"key": "OPS"}}},
		"toRef": {"id": "refs/heads/main", "repository": {"slug": "fleet", "project": {"key": "OPS"}}},
		"reviewers": [{"user": {"name": "ada.lovelace@example.com"}}]
	}`, fake.bodies[0])
}

func TestClient_Open_AdoptsTheExistingOne(t *testing.T) {
	client, fake := newTestClient(t, nil, reply{status: http.StatusConflict, fixture: "error-duplicate.json"},
		reply{status: http.StatusOK, fixture: "pull-requests-page-2.json"})
	opened, err := client.Open(t.Context(), gitops.OpenRequest{Branch: changeBranch})
	require.NoError(t, err)
	assert.Equal(t, openPull, opened)
	assert.Contains(t, fake.bodies[0], `"reviewers":[]`, "a list, not null")

	// It may have been merged or declined in between.
	client, _ = newTestClient(t, nil, reply{status: http.StatusConflict, fixture: "error-duplicate.json"},
		reply{status: http.StatusOK})
	_, err = client.Open(t.Context(), gitops.OpenRequest{Branch: changeBranch})
	assert.ErrorContains(t, err, "Only one pull request may be open")
}

func TestClient_FindOpenByBranch(t *testing.T) {
	client, fake := newTestClient(t, nil, reply{status: http.StatusOK, fixture: "pull-requests-page-1.json"},
		reply{status: http.StatusOK, fixture: "pull-requests-page-2.json"})
	found, err := client.FindOpenByBranch(t.Context(), changeBranch)
	require.NoError(t, err)
	assert.Equal(t, &openPull, found, "and not the one into another branch")
	query := "at=refs%2Fheads%2F" + strings.ReplaceAll(changeBranch, "/", "%2F") + "&direction=OUTGOING"
	assert.Equal(t, []string{"GET /pull-requests?" + query + "&state=OPEN", "GET /pull-requests?" + query + "&start=1&state=OPEN"}, fake.received)

	client, _ = newTestClient(t, nil, reply{status: http.StatusOK, fixture: "pull-requests-page-2.json"})
	found, err = client.FindOpenByBranch(t.Context(), "nanaki/other")
	require.NoError(t, err)
	assert.Nil(t, found)
}

func TestClient_DefaultBranch(t *testing.T) {
	noBranch := func(o *Options) { o.Branch = "" }
	client, fake := newTestClient(t, noBranch, reply{status: http.StatusOK}, reply{status: http.StatusNoContent})
	require.ErrorContains(t, client.Check(t.Context()), "no default branch")
	assert.Equal(t, []string{"GET ", "GET /default-branch"}, fake.received)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/default-branch") {
			_, _ = w.Write([]byte(`{"id": "refs/heads/trunk", "displayId": "trunk", "type": "BRANCH"}`))
			return
		}
		var body struct{ ToRef struct{ ID string } }
		assert.NoError(t, json.NewDecoder(r.Body).Decode(&body))
		assert.Equal(t, "refs/heads/trunk", body.ToRef.ID)
		_, _ = w.Write(fixture(t, "pull-request.json"))
	}))
	defer server.Close()
	options := testOptions
	options.BaseURL, options.Branch = server.URL, ""
	client = NewClient(options, server.Client(), noop.NewTracerProvider().Tracer(""), prometheus.NewRegistry(), zaptest.NewLogger(t))
	for range 2 {
		_, err := client.Open(t.Context(), gitops.OpenRequest{Branch: changeBranch})
		require.NoError(t, err)
	}
	assert.InDelta(t, 1, testutil.ToFloat64(client.requests.WithLabelValues("get_default_branch", "200")), 0)
	assert.InDelta(t, 2, testutil.ToFloat64(client.requests.WithLabelValues("open", "200")), 0)
}

func TestClient_Mergeability(t *testing.T) {
	for file, want := range map[string]gitops.Mergeability{
		"merge-vetoed.json": {Vetoes: []string{
			"Not all required builds are successful yet", "Not all required reviewers have approved yet",
		}},
		"merge-conflicted.json": {Conflicted: true},
	} {
		client, fake := newTestClient(t, nil, reply{status: http.StatusOK, fixture: file})
		got, err := client.Mergeability(t.Context(), 412)
		require.NoError(t, err)
		assert.Equal(t, want, got, file)
		assert.Equal(t, []string{"GET /pull-requests/412/merge"}, fake.received)
	}
	for body, want := range map[string]bool{
		`{"canMerge": true, "conflicted": false, "vetoes": []}`:  true,
		`{"canMerge": false, "conflicted": false, "vetoes": []}`: false, // For a reason that it does not tell.
		// Without canMerge, the rest has to say.
		`{"conflicted": false, "vetoes": []}`:                        true,
		`{"conflicted": true, "vetoes": []}`:                         false,
		`{"conflicted": false, "vetoes": [{"summaryMessage": "x"}]}`: false,
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(body)) }))
		options := testOptions
		options.BaseURL = server.URL
		client := NewClient(options, server.Client(), noop.NewTracerProvider().Tracer(""), prometheus.NewRegistry(), zaptest.NewLogger(t))
		got, err := client.Mergeability(t.Context(), 1)
		server.Close()
		require.NoError(t, err)
		assert.Equal(t, want, got.Mergeable, body)
	}
}

func TestClient_Merge(t *testing.T) {
	client, fake := newTestClient(t, nil, reply{status: http.StatusOK, fixture: "pull-request-merged.json"})
	merged, err := client.Merge(t.Context(), 412, 3, "Approved")
	require.NoError(t, err)
	assert.Equal(t, gitops.PullRequestMerged, merged.State)
	assert.Equal(t, mergeCommit, merged.MergeCommit)
	assert.Equal(t, firstHead, merged.Head)
	assert.Equal(t, []string{"POST /pull-requests/412/merge?version=3"}, fake.received)
	assert.JSONEq(t, `{"version": 3, "message": "Approved"}`, fake.bodies[0])

	client, fake = newTestClient(t, func(o *Options) { o.MergeStrategyID = "squash" },
		reply{status: http.StatusOK, fixture: "pull-request.json"})
	_, err = client.Merge(t.Context(), 412, 3, "Approved")
	require.ErrorContains(t, err, "is OPEN after merging")
	assert.JSONEq(t, `{"version": 3, "message": "Approved", "strategyId": "squash"}`, fake.bodies[0])
}

// Trying again with the new version would merge what the caller has never seen.
func TestClient_Merge_DoesNotRepeatWhenOutOfDate(t *testing.T) {
	client, fake := newTestClient(t, nil, reply{status: http.StatusConflict, fixture: "error-out-of-date.json"})
	_, err := client.Merge(t.Context(), 412, 3, "")
	require.ErrorIs(t, err, gitops.ErrOutOfDate)
	assert.Len(t, fake.received, 1)
}

func TestClient_Merge_AsksForTheCommit(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if requests++; requests == 1 {
			_, _ = w.Write([]byte(`{"id": 412, "state": "MERGED"}`))
			return
		}
		_, _ = w.Write(fixture(t, "pull-request-merged.json"))
	}))
	defer server.Close()
	options := testOptions
	options.BaseURL = server.URL
	merged, err := NewClient(options, server.Client(), noop.NewTracerProvider().Tracer(""), prometheus.NewRegistry(), zaptest.NewLogger(t)).Merge(t.Context(), 412, 3, "")
	require.NoError(t, err)
	assert.Equal(t, mergeCommit, merged.MergeCommit)
}

func TestClient_Decline_RepeatsWhenOutOfDate(t *testing.T) {
	outOfDate := reply{status: http.StatusConflict, fixture: "error-out-of-date.json"}
	current := reply{status: http.StatusOK, fixture: "pull-request.json"}
	client, fake := newTestClient(t, nil, outOfDate, current, reply{status: http.StatusOK})
	require.NoError(t, client.Decline(t.Context(), 412, 1, "Cancelled"))
	assert.Equal(t, []string{
		"POST /pull-requests/412/decline?version=1", "GET /pull-requests/412", "POST /pull-requests/412/decline?version=3",
	}, fake.received)
	assert.JSONEq(t, `{"version": 3, "comment": "Cancelled"}`, fake.bodies[2])

	client, _ = newTestClient(t, nil, outOfDate, current, outOfDate, current, outOfDate)
	require.ErrorIs(t, client.Decline(t.Context(), 412, 1, ""), gitops.ErrOutOfDate)
	client, _ = newTestClient(t, nil, outOfDate, reply{status: http.StatusNotFound, fixture: "error-no-such-pull-request.json"})
	assert.ErrorIs(t, client.Decline(t.Context(), 412, 1, ""), gitops.ErrUnknownPullRequest)
}

func TestClient_Comment(t *testing.T) {
	client, fake := newTestClient(t, nil, reply{status: http.StatusCreated})
	require.NoError(t, client.Comment(t.Context(), 412, "Approved in Nanaki"))
	assert.Equal(t, []string{"POST /pull-requests/412/comments"}, fake.received)
	assert.JSONEq(t, `{"text": "Approved in Nanaki"}`, fake.bodies[0])
}

func TestClient_WaitsWhenThereAreTooManyRequests(t *testing.T) {
	limited := reply{status: http.StatusTooManyRequests}
	after := func(seconds string) reply {
		return reply{status: http.StatusTooManyRequests, header: http.Header{"Retry-After": {seconds}}}
	}
	for name, test := range map[string]struct {
		replies  []reply
		want     []time.Duration // least pauses between the requests
		succeeds bool
	}{
		"backoff":         {[]reply{limited, limited, limited, limited, {status: http.StatusOK}}, []time.Duration{1, 2, 4, 8}, true},
		"gives up":        {[]reply{limited, limited, limited, limited, limited}, []time.Duration{1, 2, 4, 8}, false},
		"retry after":     {[]reply{after("7"), {status: http.StatusOK}}, []time.Duration{7}, true},
		"too long":        {[]reply{after("31")}, nil, false},
		"too long in all": {[]reply{after("20"), after("20")}, []time.Duration{20}, false},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				client, fake := newTestClient(t, nil, test.replies...)
				err := client.Comment(t.Context(), 1, "x")
				if test.succeeds {
					require.NoError(t, err)
				} else {
					require.ErrorContains(t, err, "429 Too Many Requests")
				}
				require.Len(t, fake.at, len(test.want)+1)
				for i, want := range test.want {
					pause := fake.at[i+1].Sub(fake.at[i])
					assert.GreaterOrEqual(t, pause, want*time.Second)
					assert.LessOrEqual(t, pause, want*time.Second*3/2+time.Second/100)
				}
				assert.Len(t, slices.Compact(slices.Clone(fake.bodies)), 1, "the same every time")
			})
		})
	}
}

func TestClient_LimitsItsOwnRate(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const requests = 12
		client, fake := newTestClient(t, func(o *Options) { o.RequestsPerSecond = 4 },
			slices.Repeat([]reply{{status: http.StatusOK}}, requests)...)
		for range requests {
			require.NoError(t, client.Comment(t.Context(), 1, "x"))
		}
		assert.InDelta(t, 2, fake.at[requests-1].Sub(fake.at[0]).Seconds(), 0.01, "four at once, then four per second")
	})
}

func TestClient_StopsWaitingWithItsContext(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		client, _ := newTestClient(t, nil, reply{status: http.StatusTooManyRequests, header: http.Header{"Retry-After": {"20"}}})
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		started := time.Now()
		require.ErrorIs(t, client.Comment(ctx, 1, "x"), context.DeadlineExceeded)
		assert.Equal(t, time.Second, time.Since(started))
	})
}

func TestClient_AnswersFromSomebodyElse(t *testing.T) {
	page := []byte("<html>Sign in</html>")
	status := http.StatusOK
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = w.Write(page)
	}))
	options := testOptions
	options.BaseURL = server.URL
	client := NewClient(options, server.Client(), noop.NewTracerProvider().Tracer(""), prometheus.NewRegistry(), zaptest.NewLogger(t))
	require.ErrorContains(t, client.Check(t.Context()), "not from Bitbucket's REST API")
	for _, status = range []int{http.StatusFound, http.StatusNotFound, http.StatusBadGateway} {
		_, err := client.Get(t.Context(), 1)
		var refusal *Error
		require.ErrorAs(t, err, &refusal)
		assert.Equal(t, status, refusal.Status)
		assert.NotErrorIs(t, err, gitops.ErrUnknownPullRequest, "it could be a wrong address")
	}
	server.Close()
	_, err := client.Get(t.Context(), 1)
	require.Error(t, err)
	assert.NotContains(t, err.Error(), "t0ken")
	assert.InDelta(t, 1, testutil.ToFloat64(client.requests.WithLabelValues("get", "error")), 0)
}

func TestOptions_HidesSecrets(t *testing.T) {
	secrettest.AssertHidden(t, Options{Token: secret.New("hunter2")}, "hunter2")
}

func TestClient_MakesSpansWithoutTellingBitbucket(t *testing.T) {
	var headers http.Header
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		headers = r.Header
		w.WriteHeader(http.StatusConflict)
	}))
	defer server.Close()
	spans := tracetest.NewSpanRecorder()
	options := testOptions
	options.BaseURL = server.URL
	tracer := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(spans)).Tracer("")
	_, err := NewClient(options, server.Client(), tracer, prometheus.NewRegistry(), zaptest.NewLogger(t)).Get(t.Context(), 1)
	require.Error(t, err)
	require.Len(t, spans.Ended(), 1)
	assert.Equal(t, "bitbucket get", spans.Ended()[0].Name())
	assert.Equal(t, "Error", spans.Ended()[0].Status().Code.String())
	assert.NotContains(t, headers, "Traceparent")
}
