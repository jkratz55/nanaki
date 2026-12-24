package main

import (
	"context"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/go-git/go-git/v5/plumbing/transport"
	"github.com/prometheus/client_golang/prometheus"
	"go.opentelemetry.io/otel/trace"
	"go.uber.org/zap"

	"github.com/jkratz55/nanaki/internal/clock"
	"github.com/jkratz55/nanaki/internal/outbound"
	"github.com/jkratz55/nanaki/internal/portal/authz"
	"github.com/jkratz55/nanaki/internal/portal/config"
	"github.com/jkratz55/nanaki/internal/portal/db"
	"github.com/jkratz55/nanaki/internal/portal/gitops"
	"github.com/jkratz55/nanaki/internal/portal/gitops/bitbucketdc"
	"github.com/jkratz55/nanaki/internal/portal/gitops/gitrepo"
	"github.com/jkratz55/nanaki/internal/portal/gitops/localprovider"
	"github.com/jkratz55/nanaki/internal/portal/jobs"
)

const (
	gitOpsJob = "gitops-worker"
	// The job is woken when there is something to do. This is for what was missed, and for
	// change requests that are looked at from time to time.
	gitOpsInterval = 5 * time.Second
	// gitLimit is long enough to clone a large repository for the first time.
	gitLimit = 15 * time.Minute
	// Named like its lock, which "portal reindex" takes too.
	indexerJob = gitops.IndexerLock

	bitbucketTimeout = 20 * time.Second
)

// fleet is the access to the fleet repository.
type fleet struct {
	repo  gitops.Repo
	pulls gitops.PullRequests
	// check finds out whether the settings are right.
	check func(ctx context.Context) error
	// development stands for the web pages of a Git host. It is nil if there is a real one.
	development http.Handler
}

// openFleet does not connect to the Git host yet.
func openFleet(
	ctx context.Context, settings config.Config, tracer trace.Tracer, registry *prometheus.Registry, logger *zap.Logger,
) (fleet, error) {
	gitOps := settings.GitOps
	options := gitrepo.Options{
		Branch: gitOps.Branch, WorkDir: gitOps.WorkDir, Author: gitrepo.Author{Name: gitOps.Author.Name, Email: gitOps.Author.Email},
	}
	if gitOps.Provider == config.GitProviderLocal {
		path, err := filepath.Abs(gitOps.Local.Repository)
		if err != nil {
			return fleet{}, fmt.Errorf("gitops.local.repository: %w", err)
		}
		pulls, err := localprovider.NewPullRequests(ctx, path, gitOps.Branch, settings.HTTP.PublicURL+"/dev/pull-requests")
		if err != nil {
			return fleet{}, fmt.Errorf("gitops.local.repository: %w", err)
		}
		options.URL = path
		return fleet{
			repo: gitops.NewMeteredRepo(gitrepo.New(options, clock.System{}, logger), registry), pulls: pulls,
			check: func(context.Context) error { return nil }, development: localprovider.Handler(pulls),
		}, nil
	}

	client, err := outbound.NewClient(settings.TLS.ExtraCAFile, bitbucketTimeout)
	if err != nil {
		return fleet{}, fmt.Errorf("tls.extraCaFile: %w", err)
	}
	// Fetching a large repository takes longer than any request to the API may.
	unhurried := *client
	unhurried.Timeout = 0
	gitrepo.InstallTransport(&unhurried)
	bitbucket := gitOps.Bitbucket
	options.URL = strings.TrimRight(bitbucket.BaseURL, "/") + "/scm/" + bitbucket.ProjectKey + "/" + bitbucket.RepositorySlug + ".git"
	options.Auth = gitAuth(bitbucket)
	pulls := bitbucketdc.NewClient(bitbucketdc.Options{
		BaseURL: bitbucket.BaseURL, ProjectKey: bitbucket.ProjectKey, RepositorySlug: bitbucket.RepositorySlug, Token: bitbucket.Token,
		Branch: gitOps.Branch, MergeStrategyID: bitbucket.MergeStrategyID, RequestsPerSecond: bitbucket.RequestsPerSecond,
	}, client, tracer, registry, logger)
	return fleet{
		repo: gitops.NewMeteredRepo(gitrepo.New(options, clock.System{}, logger), registry), pulls: pulls, check: pulls.Check,
	}, nil
}

func gitAuth(settings config.BitbucketConfig) transport.AuthMethod {
	if settings.GitAuth == config.GitAuthBasic {
		return gitrepo.BasicAuth(settings.Username, settings.Token)
	}
	return gitrepo.BearerAuth(settings.Token)
}

// report logs whether the Git host can be used. If not, the Portal is still good for
// everything but changes, and keeps trying.
func (f fleet) report(ctx context.Context, logger *zap.Logger) {
	if err := f.check(ctx); err != nil && ctx.Err() == nil {
		logger.Error("the fleet repository cannot be used; check the settings below gitops", zap.Error(err))
	}
}

// workerJob returns the job that carries out change requests.
func (f fleet) workerJob(
	settings config.Config, replicaID string, store *db.Store, registry *prometheus.Registry, logger *zap.Logger,
) jobs.Job {
	worker := gitops.NewWorker(gitops.WorkerSettings{
		ReplicaID: replicaID, BasePath: settings.GitOps.BasePath, PortalURL: settings.HTTP.PublicURL,
		Reviewers: settings.GitOps.DefaultReviewers, PollInterval: settings.GitOps.PollInterval,
	}, store, f.repo, f.pulls, authz.NewPolicy(settings.GitOps.AllowSelfApproval), clock.System{}, registry, logger)
	return jobs.Job{Name: gitOpsJob, Every: gitOpsInterval, Limit: gitLimit, Run: worker.Run}
}

// indexer returns what reads the fleet repository.
func (f fleet) indexer(settings config.Config, store *db.Store, registry *prometheus.Registry, logger *zap.Logger) *gitops.Indexer {
	return gitops.NewIndexer(settings.GitOps.BasePath, store, f.repo, registry, logger)
}
