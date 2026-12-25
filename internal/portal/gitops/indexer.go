package gitops

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
	"go.uber.org/zap"

	"github.com/jkratz55/nanaki/internal/portal/db"
	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
)

// IndexerLock is the name of the lock under which an Indexer has to run.
const IndexerLock = "git-indexer"

// recordTimeout is for noting why a pass has failed.
const recordTimeout = 10 * time.Second

// Indexer keeps what the Portal knows about the desired state equal to what is in the
// fleet repository, whoever has changed that (SPEC §13.6.7).
type Indexer struct {
	basePath string // of the clusters' directories in the fleet repository
	store    *db.Store
	repo     Repo
	success  prometheus.Gauge
	logger   *zap.Logger
}

// NewIndexer returns an Indexer.
func NewIndexer(basePath string, store *db.Store, repo Repo, registerer prometheus.Registerer, logger *zap.Logger) *Indexer {
	return &Indexer{
		basePath: basePath, store: store, repo: repo, logger: logger.Named("gitops.indexer"),
		success: promauto.With(registerer).NewGauge(prometheus.GaugeOpts{
			Name: "nanaki_portal_indexer_last_success_timestamp_seconds",
			Help: "When this replica last found the database up to date with the fleet repository, or brought it up to date.",
		}),
	}
}

// pass is one look at the fleet repository.
type pass struct {
	head string
	// startedAt is from before the head was read. What the worker merges later may be
	// missing there.
	startedAt time.Time
}

// Run looks at what has changed in the fleet repository. It is meant to be called again
// and again, by one replica at a time.
//
// Each file has a transaction of its own. If a pass is interrupted, the next one repeats
// it, which makes no difference for the files that were done.
func (i *Indexer) Run(ctx context.Context) error {
	err := i.run(ctx)
	if err == nil {
		i.success.SetToCurrentTime()
		return nil
	}
	if ctx.Err() != nil {
		return err // The Portal is stopping. That is nobody's fault.
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), recordTimeout)
	defer cancel()
	return errors.Join(err, i.store.RecordIndexingError(ctx, printable(err.Error())))
}

func (i *Indexer) run(ctx context.Context) error {
	state, err := i.store.BeginIndexing(ctx)
	if err != nil {
		return err
	}
	head, err := i.repo.Sync(ctx)
	if err != nil {
		return err
	}
	if err := i.store.RecordFleetHead(ctx, head); err != nil {
		return err
	}
	paths, err := i.paths(ctx, state, head)
	if err != nil {
		return err
	}
	for _, path := range paths {
		if err := i.index(ctx, pass{head: head, startedAt: state.StartedAt}, path); err != nil {
			return fmt.Errorf("index %s: %w", path, err)
		}
	}
	if state.IndexedCommit == nil || *state.IndexedCommit != head {
		i.logger.Info("fleet repository read", zap.String("commit", head), zap.Int("files", len(paths)))
	}
	return i.store.FinishIndexing(ctx, dbgen.FinishIndexingParams{
		Commit: head, StartedAt: state.StartedAt, PreviousCommit: state.IndexedCommit,
	})
}

// paths returns the files to look at. Those that are gone come last, so that a file that
// was only renamed is found under its new name first.
func (i *Indexer) paths(ctx context.Context, state dbgen.BeginIndexingRow, head string) ([]string, error) {
	changes, err := i.changes(ctx, state.IndexedCommit, head)
	if err != nil {
		return nil, err
	}
	var present, gone []string
	for _, change := range changes {
		if change.Deleted {
			gone = append(gone, change.Path)
		} else {
			present = append(present, change.Path)
		}
	}
	if state.IndexedAt != nil {
		// The worker may have recorded a merge after the indexer had looked at a later
		// commit, which somebody else had made on top of it.
		merged, err := i.store.ListPathsMergedSince(ctx, *state.IndexedAt)
		if err != nil {
			return nil, err
		}
		present = append(present, merged...)
	}
	// What was wrong with a file may not have been in the file.
	warnings, err := i.store.ListIndexerWarnings(ctx)
	if err != nil {
		return nil, err
	}
	for _, warning := range warnings {
		present = append(present, warning.Path)
	}
	if len(gone) > 0 {
		if err := i.requireFiles(ctx, head); err != nil {
			return nil, err
		}
	}
	paths := make([]string, 0, len(present)+len(gone))
	for _, path := range slices.Concat(present, gone) {
		if _, isInstance := clusterOf(i.basePath, path); isInstance && !slices.Contains(paths, path) {
			paths = append(paths, path)
		}
	}
	return paths, nil
}

// changes returns what is different since the commit that was indexed last. Without one,
// or if it is gone, that is everything.
func (i *Indexer) changes(ctx context.Context, since *string, head string) ([]FileChange, error) {
	if since != nil {
		changes, err := i.repo.ChangedFiles(ctx, *since, head, i.basePath)
		if !errors.Is(err, ErrUnknownCommit) {
			return changes, err
		}
		i.logger.Warn("the commit that was indexed last is gone; reading all files", zap.String("commit", *since))
	}
	files, err := i.repo.ListFiles(ctx, head, i.basePath)
	if err != nil {
		return nil, err
	}
	expected, err := i.store.ListFleetPaths(ctx)
	if err != nil {
		return nil, err
	}
	var changes []FileChange
	for _, path := range files {
		changes = append(changes, FileChange{Path: path})
	}
	for _, path := range expected {
		if _, found := slices.BinarySearch(files, path); !found {
			changes = append(changes, FileChange{Path: path, Deleted: true})
		}
	}
	return changes, nil
}

// requireFiles fails if there is nothing at all below the base path. Then it is not the
// instances that are gone: the settings are wrong, or somebody has made a mistake. Argo CD
// deletes nothing in that case either.
func (i *Indexer) requireFiles(ctx context.Context, head string) error {
	files, err := i.repo.ListFiles(ctx, head, i.basePath)
	if err == nil && len(files) == 0 {
		err = fmt.Errorf("the fleet repository has no files in %s, although there are instances; "+
			"check gitops.basePath and gitops.branch, or restore the directory", i.basePath)
	}
	return err
}

// index looks at a file. What is wrong with it becomes a warning for administrators, which
// goes away when the file is in order. The error is never about the file.
func (i *Indexer) index(ctx context.Context, pass pass, path string) error {
	file := &indexing{Indexer: i, pass: pass, path: path, log: i.logger.With(zap.String("file", path))}
	data, found, err := i.repo.ReadFile(ctx, pass.head, path)
	if err != nil {
		return err
	}
	warning := ""
	if file.data = data; found {
		warning, err = file.adopt(ctx)
	} else {
		err = file.forget(ctx)
	}
	reason, isObjection := errors.AsType[objection](err)
	switch {
	case errors.Is(err, errAhead):
		return nil
	case isObjection:
		warning = reason.Error()
	case db.IsRefusal(err):
		warning = "The database does not accept what is in the file: " + err.Error()
	case err != nil:
		return err
	}
	return file.warn(ctx, printable(warning))
}
