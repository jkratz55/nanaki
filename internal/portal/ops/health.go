package ops

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
	"time"
)

// checkTimeout limits the checks of one request.
const checkTimeout = 2 * time.Second

// Check is one condition of being ready.
type Check struct {
	Name string
	// Run returns nil if the condition holds. It must obey the context.
	Run func(ctx context.Context) error
}

// phase is where in its life the process is.
type phase int32

const (
	phaseStarting phase = iota
	phaseRunning
	phaseStopping
)

// Health decides whether the Portal is ready for requests. It is not until Started is
// called, and never again after Stopping.
type Health struct {
	phase  atomic.Int32
	checks atomic.Pointer[[]Check]
}

// NewHealth returns the Health of a process that is starting.
func NewHealth() *Health {
	return &Health{}
}

// Started says that the process has started completely. From now on, checks decide.
func (h *Health) Started(checks ...Check) {
	h.checks.Store(&checks)
	h.phase.CompareAndSwap(int32(phaseStarting), int32(phaseRunning))
}

// Stopping says that the process is about to end and wants no new requests.
func (h *Health) Stopping() {
	h.phase.Store(int32(phaseStopping))
}

// problems returns what keeps the Portal from being ready.
func (h *Health) problems(ctx context.Context) []string {
	switch phase(h.phase.Load()) {
	case phaseStarting:
		return []string{"starting"}
	case phaseStopping:
		return []string{"stopping"}
	}
	ctx, cancel := context.WithTimeout(ctx, checkTimeout)
	defer cancel()
	checks := *h.checks.Load()
	results := make(chan string, len(checks))
	for _, check := range checks {
		go func() {
			if err := check.Run(ctx); err != nil {
				results <- fmt.Sprintf("%s: %v", check.Name, err)
				return
			}
			results <- ""
		}()
	}
	var problems []string
	for range checks {
		if problem := <-results; problem != "" {
			problems = append(problems, problem)
		}
	}
	slices.Sort(problems)
	return problems
}

// serveReady answers whether requests may be sent to this replica.
func (h *Health) serveReady(response http.ResponseWriter, request *http.Request) {
	if problems := h.problems(request.Context()); len(problems) > 0 {
		http.Error(response, strings.Join(problems, "\n"), http.StatusServiceUnavailable)
		return
	}
	serveAlive(response, request)
}

// serveAlive answers whether the process runs. It checks nothing else, because
// restarting the Portal does not repair its database.
func serveAlive(response http.ResponseWriter, _ *http.Request) {
	_, _ = response.Write([]byte("ok\n")) // The client has gone away.
}
