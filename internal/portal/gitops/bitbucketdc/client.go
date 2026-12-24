package bitbucketdc

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"math/rand/v2"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
	"go.opentelemetry.io/otel/attribute"
	otelcodes "go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
	"go.uber.org/zap"
	"golang.org/x/time/rate"

	"github.com/jkratz55/nanaki/internal/portal/gitops"
	"github.com/jkratz55/nanaki/internal/secret"
)

const (
	branchRefs = "refs/heads/"

	maxAttempts = 5
	firstPause  = time.Second
	// The GitOps worker has a change request to itself for two minutes only. Whoever would
	// have to wait for longer than this gets the error instead, and tries again later.
	maxPauses = 30 * time.Second

	maxAnswerBytes = 8 << 20
	maxDeclines    = 3
)

// Options says which repository a Client works on, and how.
type Options struct {
	BaseURL        string // of Bitbucket
	ProjectKey     string
	RepositorySlug string
	Token          secret.Value // personal HTTP access token
	Branch         string       // target of pull requests; empty means the default branch

	MergeStrategyID   string // empty means the default of the repository
	RequestsPerSecond float64
}

// Client is a gitops.PullRequests for a repository in Bitbucket Data Center.
type Client struct {
	http     *http.Client
	tracer   trace.Tracer
	options  Options
	url      string // of the repository in the REST API
	limiter  *rate.Limiter
	requests *prometheus.CounterVec
	logger   *zap.Logger

	mutex  sync.Mutex
	target string // branch; empty until it is known
}

var _ gitops.PullRequests = (*Client)(nil)

// NewClient returns a Client that sends its requests through client, whose timeout
// applies to each of them.
func NewClient(
	options Options, client *http.Client, tracer trace.Tracer, registerer prometheus.Registerer, logger *zap.Logger,
) *Client {
	return &Client{
		http: client, tracer: tracer, options: options, target: options.Branch,
		url: strings.TrimRight(options.BaseURL, "/") + "/rest/api/latest/projects/" + url.PathEscape(options.ProjectKey) +
			"/repos/" + url.PathEscape(options.RepositorySlug),
		limiter: rate.NewLimiter(rate.Limit(options.RequestsPerSecond), int(math.Ceil(options.RequestsPerSecond))),
		requests: promauto.With(registerer).NewCounterVec(prometheus.CounterOpts{
			Name: "nanaki_portal_bitbucket_requests_total", Help: "Requests to the REST API of Bitbucket.",
		}, []string{"operation", "status"}),
		logger: logger.Named("bitbucket"),
	}
}

// Check finds out whether the address, the token and the names of the repository are right.
// It cannot tell whether the user may merge.
func (c *Client) Check(ctx context.Context) error {
	if err := c.send(ctx, call{endpoint: "get_repository", method: http.MethodGet}, &struct{}{}); err != nil {
		return err
	}
	_, err := c.targetBranch(ctx)
	return err
}

// Open implements gitops.PullRequests. If the branch has an open pull request already, it
// returns that one: an earlier attempt may have succeeded without anybody noticing.
func (c *Client) Open(ctx context.Context, request gitops.OpenRequest) (gitops.PullRequest, error) {
	target, err := c.targetBranch(ctx)
	if err != nil {
		return gitops.PullRequest{}, err
	}
	type object = map[string]any
	reference := func(branch string) object {
		return object{"id": branchRefs + branch, "repository": object{
			"slug": c.options.RepositorySlug, "project": object{"key": c.options.ProjectKey},
		}}
	}
	reviewers := make([]object, len(request.Reviewers))
	for i, name := range request.Reviewers {
		reviewers[i] = object{"user": object{"name": name}}
	}
	var opened pullRequest
	err = c.send(ctx, call{endpoint: "open", method: http.MethodPost, path: "/pull-requests", body: object{
		"title": request.Title, "description": request.Description,
		"fromRef": reference(request.Branch), "toRef": reference(target), "reviewers": reviewers,
	}}, &opened)
	var refusal *Error
	if errors.As(err, &refusal) && refusal.has(exceptionDuplicate) {
		existing, findError := c.FindOpenByBranch(ctx, request.Branch)
		if findError != nil {
			return gitops.PullRequest{}, findError
		}
		if existing != nil {
			return *existing, nil
		}
	}
	if err != nil {
		return gitops.PullRequest{}, err
	}
	return opened.convert(), nil
}

// Get implements gitops.PullRequests.
func (c *Client) Get(ctx context.Context, id int64) (gitops.PullRequest, error) {
	var found pullRequest
	err := c.send(ctx, call{endpoint: "get", method: http.MethodGet, path: pullPath(id, "")}, &found)
	if err != nil {
		return gitops.PullRequest{}, err
	}
	return found.convert(), nil
}

// FindOpenByBranch implements gitops.PullRequests. Pull requests into other branches than
// the target do not count.
func (c *Client) FindOpenByBranch(ctx context.Context, branch string) (*gitops.PullRequest, error) {
	target, err := c.targetBranch(ctx)
	if err != nil {
		return nil, err
	}
	query := url.Values{"at": {branchRefs + branch}, "direction": {"OUTGOING"}, "state": {"OPEN"}}
	for {
		var page struct {
			Values        []pullRequest `json:"values"`
			IsLastPage    bool          `json:"isLastPage"`
			NextPageStart *int          `json:"nextPageStart"`
		}
		if err := c.send(ctx, call{endpoint: "find", method: http.MethodGet, path: "/pull-requests", query: query}, &page); err != nil {
			return nil, err
		}
		for _, found := range page.Values {
			if found.FromRef.ID == branchRefs+branch && found.ToRef.ID == branchRefs+target {
				return new(found.convert()), nil
			}
		}
		if page.IsLastPage || page.NextPageStart == nil {
			return nil, nil //nolint:nilnil // The interface says so.
		}
		query.Set("start", strconv.Itoa(*page.NextPageStart))
	}
}

// Mergeability implements gitops.PullRequests.
func (c *Client) Mergeability(ctx context.Context, id int64) (gitops.Mergeability, error) {
	var answer struct {
		CanMerge   *bool `json:"canMerge"`
		Conflicted bool  `json:"conflicted"`
		Vetoes     []struct {
			SummaryMessage string `json:"summaryMessage"`
		} `json:"vetoes"`
	}
	err := c.send(ctx, call{endpoint: "mergeability", method: http.MethodGet, path: pullPath(id, "/merge")}, &answer)
	if err != nil {
		return gitops.Mergeability{}, err
	}
	result := gitops.Mergeability{Mergeable: !answer.Conflicted && len(answer.Vetoes) == 0, Conflicted: answer.Conflicted}
	if answer.CanMerge != nil {
		result.Mergeable = *answer.CanMerge
	}
	for _, veto := range answer.Vetoes {
		result.Vetoes = append(result.Vetoes, veto.SummaryMessage)
	}
	return result, nil
}

// Merge implements gitops.PullRequests.
func (c *Client) Merge(ctx context.Context, id int64, version int, message string) (gitops.PullRequest, error) {
	body := map[string]any{"version": version, "message": message}
	if c.options.MergeStrategyID != "" {
		body["strategyId"] = c.options.MergeStrategyID
	}
	var answer pullRequest
	err := c.send(ctx, call{
		endpoint: "merge", method: http.MethodPost, path: pullPath(id, "/merge"), query: versionQuery(version), body: body,
	}, &answer)
	if err != nil {
		return gitops.PullRequest{}, err
	}
	merged := answer.convert()
	if merged.State != gitops.PullRequestMerged {
		return gitops.PullRequest{}, fmt.Errorf("pull request %d is %s after merging it", id, merged.State)
	}
	if merged.MergeCommit != "" {
		return merged, nil
	}
	return c.Get(ctx, id)
}

// Decline implements gitops.PullRequests. It does not insist on the version, because
// whatever has changed, the pull request is not wanted.
func (c *Client) Decline(ctx context.Context, id int64, version int, comment string) error {
	for attempt := 1; ; attempt++ {
		body := map[string]any{"version": version}
		if comment != "" {
			body["comment"] = comment
		}
		err := c.send(ctx, call{
			endpoint: "decline", method: http.MethodPost, path: pullPath(id, "/decline"), query: versionQuery(version), body: body,
		}, &struct{}{})
		if attempt == maxDeclines || !errors.Is(err, gitops.ErrOutOfDate) {
			return err
		}
		current, err := c.Get(ctx, id)
		if err != nil {
			return err
		}
		version = current.Version
	}
}

// Comment implements gitops.PullRequests.
func (c *Client) Comment(ctx context.Context, id int64, text string) error {
	return c.send(ctx, call{
		endpoint: "comment", method: http.MethodPost, path: pullPath(id, "/comments"), body: map[string]any{"text": text},
	}, &struct{}{})
}

// targetBranch returns the branch that pull requests go to. It asks at most once, like
// package gitrepo, so that the two cannot come to work on different branches.
func (c *Client) targetBranch(ctx context.Context) (string, error) {
	c.mutex.Lock()
	target := c.target
	c.mutex.Unlock()
	if target != "" {
		return target, nil
	}
	var branch struct {
		ID string `json:"id"`
	}
	if err := c.send(ctx, call{endpoint: "get_default_branch", method: http.MethodGet, path: "/default-branch"}, &branch); err != nil {
		return "", err
	}
	name, isBranch := strings.CutPrefix(branch.ID, branchRefs)
	if !isBranch || name == "" {
		return "", errors.New("the fleet repository has no default branch; it may be empty")
	}
	c.mutex.Lock()
	defer c.mutex.Unlock()
	c.target = name
	return name, nil
}

// call is a request to the REST API.
type call struct {
	endpoint     string // label for metrics
	method, path string // below the repository
	query        url.Values
	body         any
}

// send makes a request and decodes the answer into result. If Bitbucket says that there
// are too many requests, it waits and repeats this one, which had no effect.
func (c *Client) send(ctx context.Context, request call, result any) error {
	var body []byte
	if request.body != nil {
		var err error
		if body, err = json.Marshal(request.body); err != nil {
			return fmt.Errorf("%s: %w", request.endpoint, err)
		}
	}
	backoff, paused := firstPause, time.Duration(0)
	for attempt := 1; ; attempt++ {
		answered, err := c.attempt(ctx, request, body)
		if err != nil {
			return fmt.Errorf("%s: %w", request.endpoint, err)
		}
		if answered.status != http.StatusTooManyRequests {
			if err := answered.decode(result); err != nil {
				return fmt.Errorf("%s: %w", request.endpoint, err)
			}
			return nil
		}
		pause := backoff + rand.N(backoff/2) //nolint:gosec // Only spreads the requests of several replicas.
		if answered.retryAfter > 0 {
			pause = answered.retryAfter
		}
		if attempt == maxAttempts || paused+pause > maxPauses {
			return fmt.Errorf("%s: %w", request.endpoint, newError(answered.status, answered.body))
		}
		c.logger.Warn("bitbucket limits the rate of requests", zap.String("endpoint", request.endpoint), zap.Duration("retry_in_seconds", pause))
		select {
		case <-ctx.Done():
			return fmt.Errorf("%s: %w", request.endpoint, ctx.Err())
		case <-time.After(pause):
		}
		paused += pause
		backoff *= 2
	}
}

func (c *Client) attempt(ctx context.Context, request call, body []byte) (answer, error) {
	if err := c.limiter.Wait(ctx); err != nil {
		return answer{}, err
	}
	address := c.url + request.path
	if len(request.query) > 0 {
		address += "?" + request.query.Encode()
	}
	message, err := http.NewRequestWithContext(ctx, request.method, address, bytes.NewReader(body))
	if err != nil {
		return answer{}, err
	}
	message.Header.Set("Authorization", "Bearer "+c.options.Token.Reveal())
	message.Header.Set("Accept", "application/json")
	if body != nil {
		message.Header.Set("Content-Type", "application/json")
	}
	// Bitbucket does not get to know the trace: it is none of its business.
	_, span := c.tracer.Start(ctx, "bitbucket "+request.endpoint, trace.WithSpanKind(trace.SpanKindClient),
		trace.WithAttributes(attribute.String("http.request.method", request.method)))
	defer span.End()
	response, err := c.http.Do(message)
	if err != nil {
		span.SetStatus(otelcodes.Error, "no answer")
		c.requests.WithLabelValues(request.endpoint, "error").Inc()
		return answer{}, err
	}
	defer func() { _ = response.Body.Close() }()
	c.requests.WithLabelValues(request.endpoint, strconv.Itoa(response.StatusCode)).Inc()
	span.SetAttributes(attribute.Int("http.response.status_code", response.StatusCode))
	if response.StatusCode >= http.StatusBadRequest {
		span.SetStatus(otelcodes.Error, "")
	}
	content, err := io.ReadAll(io.LimitReader(response.Body, maxAnswerBytes))
	if err != nil {
		return answer{}, fmt.Errorf("read the answer: %w", err)
	}
	seconds, _ := strconv.Atoi(response.Header.Get("Retry-After")) // Bitbucket never sends a date.
	return answer{status: response.StatusCode, retryAfter: time.Duration(seconds) * time.Second, body: content}, nil
}

// answer is a response whose body has been read.
type answer struct {
	status     int
	retryAfter time.Duration // 0 if Bitbucket did not say
	body       []byte
}

func (a answer) decode(result any) error {
	if a.status < http.StatusOK || a.status >= http.StatusMultipleChoices {
		return newError(a.status, a.body)
	}
	if a.status == http.StatusNoContent {
		return nil
	}
	if err := json.Unmarshal(a.body, result); err != nil {
		return fmt.Errorf("the answer is not from Bitbucket's REST API: %w", err)
	}
	return nil
}

func pullPath(id int64, rest string) string {
	return "/pull-requests/" + strconv.FormatInt(id, 10) + rest
}

func versionQuery(version int) url.Values {
	return url.Values{"version": {strconv.Itoa(version)}}
}
