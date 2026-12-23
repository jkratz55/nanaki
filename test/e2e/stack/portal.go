package stack

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"time"
)

// Portal is one replica.
type Portal struct {
	stack   *Stack
	name    string
	process *process

	http, grpc, ops string // addresses
}

func (p *Portal) awaitReady(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	for {
		if status, _, err := p.get(ctx, "/readyz"); err == nil && status == http.StatusOK {
			return nil
		}
		if p.process.hasEnded() {
			return fmt.Errorf("%s has ended: see its log in %s/logs", p.name, p.stack.directory)
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("%s does not become ready: %w", p.name, ctx.Err())
		case <-time.After(200 * time.Millisecond):
		}
	}
}

// get asks the listener for operators.
func (p *Portal) get(ctx context.Context, path string) (status int, body string, err error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+p.ops+path, http.NoBody)
	if err != nil {
		return 0, "", err
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return 0, "", err
	}
	defer func() { _ = response.Body.Close() }()
	content, err := io.ReadAll(response.Body)
	return response.StatusCode, string(content), err
}

var agentsConnected = regexp.MustCompile(`(?m)^nanaki_portal_agents_connected (\d+)$`)

// HasAgent reports whether the Agent is connected to this replica.
func (p *Portal) HasAgent(ctx context.Context) bool {
	_, metrics, err := p.get(ctx, "/metrics")
	if err != nil {
		return false
	}
	match := agentsConnected.FindStringSubmatch(metrics)
	return match != nil && match[1] != "0"
}

// Stop lets the replica end properly.
func (p *Portal) Stop() {
	p.forget()
	p.process.stop()
}

// Kill is what happens if the node of the replica is lost.
func (p *Portal) Kill() {
	p.process.kill()
	p.forget()
}

func (p *Portal) forget() {
	p.stack.web.remove(p.http)
	p.stack.hub.remove(p.grpc)
}
