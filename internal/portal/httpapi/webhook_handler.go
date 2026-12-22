package httpapi

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/labstack/echo/v5"
	"go.uber.org/zap"

	"github.com/jkratz55/nanaki/internal/logging"
	"github.com/jkratz55/nanaki/internal/portal/config"
	"github.com/jkratz55/nanaki/internal/portal/db"
	"github.com/jkratz55/nanaki/internal/portal/events"
	"github.com/jkratz55/nanaki/internal/portal/gitops"
	"github.com/jkratz55/nanaki/internal/portal/gitops/bitbucketdc"
)

const (
	webhookPath = "/webhooks/bitbucket"
	// Bitbucket stops sending to whoever is slow or fails, and what it sends is a hint only.
	webhookTimeout = time.Second
)

// webhookHandler receives what Bitbucket sends when something happens in the fleet
// repository (SPEC §13.6.8). It only wakes those who then ask Bitbucket themselves.
type webhookHandler struct {
	settings config.GitOpsConfig
	store    *db.Store
	logger   *zap.Logger
}

// register adds the route, unless the endpoint is disabled.
func (h *webhookHandler) register(router *echo.Echo) {
	if h.settings.Provider == config.GitProviderBitbucketDataCenter && !h.settings.Bitbucket.WebhookSecret.IsEmpty() {
		router.POST(webhookPath, h.receive)
	}
}

func (h *webhookHandler) receive(c *echo.Context) error {
	request := c.Request()
	body, err := io.ReadAll(request.Body)
	if err != nil {
		return err // For example that it is too large.
	}
	webhook, err := bitbucketdc.ParseWebhook(request.Header, body, h.settings.Bitbucket.WebhookSecret)
	if err != nil {
		logging.FromContext(request.Context(), h.logger).Warn("webhook refused", zap.Error(err))
		return err
	}
	if webhook.Verified {
		ctx, cancel := context.WithTimeout(request.Context(), webhookTimeout)
		defer cancel()
		if err := h.store.WithTx(ctx, func(tx *db.Tx) error { return h.apply(ctx, tx, webhook) }); err != nil {
			return fmt.Errorf("webhook: %w", err)
		}
	}
	return c.NoContent(http.StatusOK)
}

func (h *webhookHandler) apply(ctx context.Context, tx *db.Tx, webhook bitbucketdc.Webhook) error {
	if err := tx.RecordWebhook(ctx); err != nil {
		return err
	}
	if webhook.PullRequestID != 0 {
		hastened, err := tx.HastenChangeRequest(ctx, webhook.PullRequestID)
		if err != nil {
			return err
		}
		if hastened > 0 {
			return events.Notify(ctx, tx.Queries, events.ChannelChanges, "")
		}
	}
	if slices.ContainsFunc(webhook.Branches, h.isFleetBranch) {
		return events.Notify(ctx, tx.Queries, events.ChannelFleet, "")
	}
	return nil
}

// isFleetBranch reports whether a branch could be the one that holds the desired state.
// Which one is the default branch is not known here; at least it is none of the Portal's.
func (h *webhookHandler) isFleetBranch(name string) bool {
	if h.settings.Branch == "" {
		return !strings.HasPrefix(name, gitops.BranchPrefix)
	}
	return name == h.settings.Branch
}
