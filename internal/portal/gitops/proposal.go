package gitops

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"github.com/jkratz55/nanaki/internal/instancespec"
	"github.com/jkratz55/nanaki/internal/manifest"
	"github.com/jkratz55/nanaki/internal/portal/audit"
	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
	"github.com/jkratz55/nanaki/internal/portal/instances"
)

// proposal handles a change request that has no pull request yet.
type proposal struct{ *task }

// run opens the pull request (SPEC §13.6.5, "pending").
func (p proposal) run(ctx context.Context) (time.Duration, error) {
	if p.change.Branch != nil {
		done, err := p.resume(ctx)
		if done || err != nil {
			return 0, err
		}
	}
	head, err := p.repo.Sync(ctx)
	if err != nil {
		return 0, err
	}
	file, found, err := p.repo.ReadFile(ctx, head, p.file())
	if err != nil {
		return 0, err
	}
	if p.isDone(file, found) {
		return 0, p.enterAs(ctx, StatusMerged, "change_request.nothing_to_do", func(next *dbgen.ChangeRequest) {
			next.MergeCommit = &head
		})
	}
	if err := p.checkBase(file, found); err != nil {
		return 0, err
	}
	request, inputs, err := p.render(ctx, head)
	if err != nil {
		return 0, err
	}
	// The branch is noted before there is one, so that it is found again after a crash.
	err = p.save(ctx, func(next *dbgen.ChangeRequest) {
		next.Branch, next.BaseCommit, next.RenderInputs, next.CommitSha = &request.Branch, &head, inputs, nil
	})
	if err != nil {
		return 0, err
	}
	commit, err := p.repo.PushBranch(ctx, request)
	if err != nil {
		return 0, err
	}
	if err := p.store.RecordPush(ctx); err != nil {
		return 0, err
	}
	if err := p.save(ctx, func(next *dbgen.ChangeRequest) { next.CommitSha = &commit }); err != nil {
		return 0, p.undo(ctx, err)
	}
	return 0, p.open(ctx)
}

// resume finds out how far an earlier attempt got. If there is a pull request already and
// it is as it should be, that is all there is to do. Otherwise whatever there is goes away.
func (p proposal) resume(ctx context.Context) (done bool, err error) {
	pull, err := p.pulls.FindOpenByBranch(ctx, p.branch())
	if err != nil {
		return false, err
	}
	if pull != nil && p.change.CommitSha != nil && pull.Head == *p.change.CommitSha {
		return true, p.enterOpen(ctx, *pull)
	}
	_, err = p.withdraw(ctx, "Nanaki opens a new pull request for this change.")
	return false, err
}

// isDone reports whether the fleet repository is already as the change request wants it.
// Somebody may have merged the pull request before the Portal had noted that it exists.
func (p proposal) isDone(file []byte, found bool) bool {
	if !found {
		return p.change.Type == instances.TypeDelete
	}
	parsed, err := manifest.Parse(file)
	return err == nil && parsed.ChangeID == p.change.ID && p.change.RenderInputs != nil
}

// checkBase makes sure that the file is what the change request is based on.
func (p proposal) checkBase(file []byte, found bool) error {
	if p.change.Type == instances.TypeCreate {
		if found {
			return failure{"file_exists", "The fleet repository already has a file for an instance of this name: " + p.file()}
		}
		return p.checkName()
	}
	stale := failure{"stale_base", "The instance has changed in the fleet repository since this was requested. Look at it and request the change again."}
	if !found {
		return stale
	}
	parsed, err := manifest.Parse(file)
	if err != nil || parsed.Spec == nil {
		return failure{"stale_base", "The file of the instance in the fleet repository cannot be read. Somebody has to repair it: " + p.file()}
	}
	if parsed.InstanceID != p.instance.ID || len(instances.Compare(p.change.SpecBefore, parsed.Spec)) > 0 {
		return stale
	}
	if p.change.Type == instances.TypeDelete || p.change.OverwriteManualEdits {
		return nil
	}
	inputs := p.instance.RenderInputs
	p.foundEdits = p.instance.ManifestDrift || !manifest.IsUntouched(file) && inputs != nil &&
		!manifest.IsCanonical(file, *parsed.Spec, inputs.Settings, inputs.Version, parsed.Meta())
	if p.foundEdits {
		return failure{"manifest_drift", "The file of the instance was edited by hand. Request the change again and confirm that this is to be overwritten."}
	}
	return nil
}

// render returns the commit to push, and what it was made from.
func (p proposal) render(ctx context.Context, head string) (PushRequest, *manifest.RenderInputs, error) {
	request := PushRequest{Branch: p.branch(), Base: head, Message: p.description().commitMessage()}
	if p.change.Type == instances.TypeDelete {
		request.Edits = []FileEdit{{Path: p.file()}}
		return request, nil, nil
	}
	spec := *p.change.SpecAfter
	inputs, err := p.inputs(ctx, spec)
	if err != nil {
		return request, nil, err
	}
	content, err := manifest.Render(spec, inputs.Settings, inputs.Version, manifest.RenderMeta{
		InstanceID: p.instance.ID, ChangeID: p.change.ID, RequestedBy: p.requester,
	})
	if err != nil {
		return request, nil, failure{"render_failed", err.Error()}
	}
	request.Edits = []FileEdit{{Path: p.file(), Content: content}}
	_, found, err := p.repo.ReadFile(ctx, head, markerPath(p.file()))
	if err != nil || found {
		return request, inputs, err
	}
	content, err = marker(p.cluster, spec.Engine, p.instance.Namespace)
	if err != nil {
		return request, nil, err
	}
	request.Edits = append(request.Edits, FileEdit{Path: markerPath(p.file()), Content: content})
	return request, inputs, nil
}

// inputs returns what the spec is rendered from now.
func (p proposal) inputs(ctx context.Context, spec instancespec.InstanceSpec) (*manifest.RenderInputs, error) {
	if p.instance.EnvironmentID == nil {
		return nil, failure{"render_failed", "The instance does not belong to an environment any more."}
	}
	environment, err := p.store.GetEnvironment(ctx, *p.instance.EnvironmentID)
	if err != nil {
		return nil, err
	}
	if err := instances.CheckNamespace(p.instance, environment); err != nil {
		return nil, failure{"render_failed", err.Error()}
	}
	inputs, err := currentInputs(ctx, p.store.Queries, environment, spec)
	if err == nil && inputs == nil {
		err = failure{"render_failed", fmt.Sprintf("Version %s is not in the catalog any more.", spec.Version)}
	}
	return inputs, err
}

// currentInputs returns the settings of the environment and the catalog's entry for the
// version, or nil if the catalog does not have it.
func currentInputs(
	ctx context.Context, queries *dbgen.Queries, environment dbgen.Environment, spec instancespec.InstanceSpec,
) (*manifest.RenderInputs, error) {
	version, err := queries.FindVersion(ctx, dbgen.FindVersionParams{Engine: spec.Engine, Version: spec.Version})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil //nolint:nilnil // Documented above.
	}
	if err != nil {
		return nil, err
	}
	return &manifest.RenderInputs{
		Settings: environment.Settings,
		Version:  instancespec.VersionRef{Version: version.Version, Image: version.Image, Status: version.Status},
	}, nil
}

// open opens the pull request for the branch.
func (p proposal) open(ctx context.Context) error {
	text := p.description()
	request := OpenRequest{Branch: p.branch(), Title: text.title(), Description: text.pullRequest()}
	if p.needsApproval() {
		request.Reviewers = p.settings.Reviewers
	}
	pull, err := p.pulls.Open(ctx, request)
	if err != nil {
		return err
	}
	return p.undo(ctx, p.enterOpen(ctx, pull))
}

func (p proposal) needsApproval() bool {
	return p.change.MergePolicy == string(instancespec.MergePolicyApproval)
}

func (p proposal) enterOpen(ctx context.Context, pull PullRequest) error {
	status := StatusOpen
	if p.needsApproval() {
		status = StatusAwaitingApproval
	}
	return p.enter(ctx, status, func(next *dbgen.ChangeRequest) {
		next.PRID, next.PRURL, next.PRVersion = &pull.ID, &pull.URL, new(int32(pull.Version)) //nolint:gosec // A small number.
	}, audit.Value("pullRequest", pull.ID), audit.Value("url", pull.URL))
}

// undo removes what this attempt has made if the change request was closed meanwhile. If
// another replica goes on with it, that one finds everything by itself.
func (p proposal) undo(ctx context.Context, cause error) error {
	if !errors.Is(cause, errLost) {
		return cause
	}
	status, err := p.store.FindChangeStatus(ctx, p.change.ID)
	if err != nil {
		return errors.Join(cause, err)
	}
	if !Status(status).isClosed() {
		return cause
	}
	if _, err := p.withdraw(ctx, "The change request was closed in Nanaki."); err != nil {
		p.log.Warn("leftovers of a closed change request not removed", zap.Error(err))
	}
	return cause
}
