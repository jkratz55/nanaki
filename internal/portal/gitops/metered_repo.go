package gitops

import (
	"context"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

// meteredRepo counts the operations of a Repo that talk to the Git host.
type meteredRepo struct {
	Repo
	requests *prometheus.CounterVec
}

// NewMeteredRepo returns a Repo that does the same as repo and has metrics.
func NewMeteredRepo(repo Repo, registerer prometheus.Registerer) Repo {
	return &meteredRepo{Repo: repo, requests: promauto.With(registerer).NewCounterVec(prometheus.CounterOpts{
		Name: "nanaki_portal_git_requests_total",
		Help: "Operations on the remote fleet repository with the Git protocol, by result (succeeded, failed).",
	}, []string{"operation", "result"})}
}

func (r *meteredRepo) count(operation string, err error) {
	result := "succeeded"
	if err != nil {
		result = "failed"
	}
	r.requests.WithLabelValues(operation, result).Inc()
}

// Sync implements Repo.
func (r *meteredRepo) Sync(ctx context.Context) (string, error) {
	head, err := r.Repo.Sync(ctx)
	r.count("fetch", err)
	return head, err
}

// PushBranch implements Repo.
func (r *meteredRepo) PushBranch(ctx context.Context, request PushRequest) (string, error) {
	commit, err := r.Repo.PushBranch(ctx, request)
	r.count("push", err)
	return commit, err
}

// RemoteBranchHead implements Repo.
func (r *meteredRepo) RemoteBranchHead(ctx context.Context, branch string) (string, bool, error) {
	commit, found, err := r.Repo.RemoteBranchHead(ctx, branch)
	r.count("list", err)
	return commit, found, err
}

// DeleteRemoteBranch implements Repo.
func (r *meteredRepo) DeleteRemoteBranch(ctx context.Context, branch string) error {
	err := r.Repo.DeleteRemoteBranch(ctx, branch)
	r.count("delete_branch", err)
	return err
}
