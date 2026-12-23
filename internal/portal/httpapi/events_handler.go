package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"time"

	"github.com/labstack/echo/v5"
	"github.com/prometheus/client_golang/prometheus"
	"go.uber.org/zap"

	"github.com/jkratz55/nanaki/internal/logging"
	"github.com/jkratz55/nanaki/internal/portal/auth"
	"github.com/jkratz55/nanaki/internal/portal/authz"
	"github.com/jkratz55/nanaki/internal/portal/events"
)

const (
	// eventsRoute is written by hand, because the generated code cannot stream events.
	eventsRoute = basePath + "/events"
	// keepaliveInterval is how often a stream shows that it still works, and how long it
	// can take until a change of what its caller may see has an effect.
	keepaliveInterval = 20 * time.Second
	// streamWriteTimeout is how long a client may take to accept an event.
	streamWriteTimeout = 10 * time.Second
	// recheckTimeout is how long the database may take to say who the caller is.
	recheckTimeout = 10 * time.Second
)

// eventsHandler tells browsers what has changed (SPEC §13.13).
type eventsHandler struct {
	broker        *events.Broker
	authenticator *auth.Authenticator
	policy        authz.Policy // Its settings are only about change requests that people approve.
	stopping      <-chan struct{}
	keepalive     time.Duration
	writeTimeout  time.Duration
	subscribers   prometheus.Gauge
	logger        *zap.Logger
}

func newEventsHandler(dependencies Dependencies, stopping <-chan struct{}) *eventsHandler {
	h := &eventsHandler{
		broker: dependencies.Events, authenticator: dependencies.Authenticator, stopping: stopping,
		keepalive: keepaliveInterval, writeTimeout: streamWriteTimeout, logger: dependencies.Logger.Named("events"),
		subscribers: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "nanaki_portal_sse_subscribers", Help: "Open event streams of this replica.",
		}),
	}
	dependencies.Metrics.MustRegister(h.subscribers)
	return h
}

// stream sends events until the client goes away, their access ends or this replica stops.
func (h *eventsHandler) stream(c *echo.Context) error {
	request := c.Request()
	subscription := h.broker.Subscribe()
	defer subscription.Close()
	// Only now, so that signing out in the meantime does not go unnoticed.
	caller, err := h.authenticator.Recheck(request.Context(), request)
	if err != nil {
		return err
	}
	h.subscribers.Inc()
	defer h.subscribers.Dec()
	out := &eventStream{response: c.Response(), controller: http.NewResponseController(c.Response()), timeout: h.writeTimeout}
	if err := out.begin(); err != nil {
		return nil //nolint:nilerr // The client has gone away.
	}
	err = h.forward(request, caller, subscription, out)
	if err != nil && !errors.Is(err, auth.ErrUnauthenticated) && request.Context().Err() == nil {
		logging.FromContext(request.Context(), h.logger).Info("event stream cut off", zap.Error(err))
	}
	return nil // It is too late for another answer.
}

// forward passes on what the caller may know. The error says why it cannot continue.
func (h *eventsHandler) forward(
	request *http.Request, caller auth.Caller, subscription *events.Subscription, out *eventStream,
) error {
	keepalive := time.NewTicker(h.keepalive)
	defer keepalive.Stop()
	for {
		var err error
		select {
		case <-request.Context().Done():
			return nil
		case <-h.stopping:
			return nil
		case event, isOpen := <-subscription.Events():
			switch {
			case !isOpen:
				return errors.New("the client is too slow")
			case event.Type == events.SessionEnded && event.ID == caller.Key():
				return nil
			case event.Type == events.Resync: // That the session has ended may have been missed too.
				caller, err = h.recheck(request, caller, func(bool) error { return out.send(event) })
			case h.mayKnow(caller, event):
				err = out.send(event)
			}
		case <-keepalive.C:
			caller, err = h.recheck(request, caller, func(hasChanged bool) error {
				if hasChanged { // The caller has not been told about what they see only now.
					return out.send(events.Event{Type: events.Resync})
				}
				return out.keepAlive()
			})
		}
		if err != nil {
			return err
		}
	}
}

// recheck finds out what the caller may see now. If they still have access, it calls next
// with whether that has changed.
func (h *eventsHandler) recheck(request *http.Request, before auth.Caller, next func(hasChanged bool) error) (auth.Caller, error) {
	ctx, cancel := context.WithTimeout(request.Context(), recheckTimeout)
	defer cancel()
	now, err := h.authenticator.Recheck(ctx, request)
	if err != nil {
		return now, err
	}
	return now, next(now.IsAdmin != before.IsAdmin || !maps.Equal(now.Teams, before.Teams))
}

// mayKnow reports whether the caller may see what has changed.
func (h *eventsHandler) mayKnow(caller auth.Caller, event events.Event) bool {
	var needed authz.Action
	switch event.Type {
	case events.InstanceUpdated, events.OperationUpdated:
		needed = authz.InstanceRead
	case events.ChangeRequestUpdated:
		needed = authz.ChangeRead
	case events.ClusterUpdated:
		return true // Instances show whether their cluster is connected, and the catalog tells everybody.
	default: // Not for clients.
		return false
	}
	return h.policy.Authorize(caller.Identity, needed, authz.Resource{TeamID: event.TeamID}) == nil
}

// eventStream writes server-sent events.
type eventStream struct {
	response   http.ResponseWriter
	controller *http.ResponseController
	timeout    time.Duration // for each event
}

func (s *eventStream) begin() error {
	header := s.response.Header()
	header.Set(echo.HeaderContentType, "text/event-stream")
	header.Set("X-Accel-Buffering", "no") // Some proxies would otherwise collect events.
	s.response.WriteHeader(http.StatusOK)
	return s.write(": connected\n\n") // The client learns that it has worked.
}

// send tells the client what has changed, and nothing else that the event contains.
func (s *eventStream) send(event events.Event) error {
	data, err := json.Marshal(struct {
		ID string `json:"id"`
	}{event.ID})
	if err != nil {
		return err
	}
	return s.write(fmt.Sprintf("event: %s\ndata: %s\n\n", event.Type, data))
}

func (s *eventStream) keepAlive() error {
	return s.write(": keepalive\n\n")
}

// write fails if the client does not accept the text in time. The limit does not outlast
// the request.
func (s *eventStream) write(text string) error {
	if err := s.controller.SetWriteDeadline(time.Now().Add(s.timeout)); err != nil {
		return err
	}
	if _, err := s.response.Write([]byte(text)); err != nil {
		return err
	}
	return s.controller.Flush()
}
