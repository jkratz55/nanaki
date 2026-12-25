package gitops

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"github.com/jkratz55/nanaki/internal/instancespec"
	"github.com/jkratz55/nanaki/internal/logging"
	"github.com/jkratz55/nanaki/internal/manifest"
	"github.com/jkratz55/nanaki/internal/naming"
	"github.com/jkratz55/nanaki/internal/portal/audit"
	"github.com/jkratz55/nanaki/internal/portal/db"
	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
	"github.com/jkratz55/nanaki/internal/portal/events"
	"github.com/jkratz55/nanaki/internal/portal/instances"
	"github.com/jkratz55/nanaki/internal/portal/problem"
)

// errAhead means that the worker has merged something that the head may not contain. The
// next pass looks at the file again.
var errAhead = errors.New("the instance was changed since the pass began")

// unusable are the rules without which a spec cannot be shown or changed. If it breaks
// others, it is in force nevertheless, because Argo CD applies it.
var unusable = []instancespec.Code{
	instancespec.CodeUnsupportedSpecVersion, instancespec.CodeInvalidName, instancespec.CodeEngineOptionsMismatch,
}

// indexing brings the database up to date with one file.
type indexing struct {
	*Indexer
	pass
	path   string
	data   []byte
	parsed manifest.Parsed
	log    *zap.Logger
}

// warn replaces the warnings about the file. An empty text means that there is none.
func (f *indexing) warn(ctx context.Context, message string) error {
	name := printable(f.path)
	return f.store.WithTx(ctx, func(tx *db.Tx) error {
		if err := tx.ResolveOutdatedWarnings(ctx, dbgen.ResolveOutdatedWarningsParams{Path: name, Message: message}); err != nil {
			return err
		}
		if message == "" {
			return nil
		}
		inserted, err := tx.InsertIndexerWarning(ctx, dbgen.InsertIndexerWarningParams{
			ID: naming.NewID(), Path: name, Commit: f.head, Message: message,
		})
		if inserted > 0 {
			f.log.Warn("something is wrong with a file of the fleet repository", zap.String("problem", message))
		}
		return err
	})
}

// adopt makes the file the desired state of its instance.
func (f *indexing) adopt(ctx context.Context) (warning string, err error) {
	if f.parsed, err = parseFile(f.data); err != nil {
		return "", err
	}
	if err := f.requireOnlyFile(ctx); err != nil {
		return "", err
	}
	return db.InTx(ctx, f.store, func(tx *db.Tx) (string, error) {
		environment, err := f.environment(ctx, tx)
		if err != nil {
			return "", err
		}
		row, err := f.lock(ctx, tx, environment)
		if err != nil {
			return "", err
		}
		problems, err := instances.CheckFound(ctx, tx.Queries, *f.parsed.Spec, row.DesiredSpec, environment)
		if err != nil {
			return "", err
		}
		warning := describeProblems(problems)
		if err := instances.CheckNamespace(row, environment); err != nil {
			warning = strings.TrimSpace(warning + "\n" + err.Error())
		}
		if slices.ContainsFunc(problems, func(p instancespec.FieldError) bool { return slices.Contains(unusable, p.Code) }) {
			return "", objection(warning)
		}
		return warning, f.update(ctx, tx, row, environment)
	})
}

func describeProblems(problems []instancespec.FieldError) string {
	if len(problems) == 0 {
		return ""
	}
	lines := make([]string, len(problems))
	for i, problem := range problems {
		lines[i] = problem.Error()
	}
	return "The settings of the instance are not in order: " + strings.Join(lines, "; ")
}

// requireOnlyFile objects to a copy of the file that the instance has already.
func (f *indexing) requireOnlyFile(ctx context.Context) error {
	row, err := f.store.GetInstance(ctx, f.parsed.InstanceID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil || row.Instance.GitPath == nil || *row.Instance.GitPath == f.path {
		return err
	}
	data, found, err := f.repo.ReadFile(ctx, f.head, *row.Instance.GitPath)
	if err != nil || !found {
		return err
	}
	if other, err := parseFile(data); err != nil || other.InstanceID != f.parsed.InstanceID {
		return nil //nolint:nilerr // That file has a warning of its own.
	}
	return objection("The file is about the same instance as " + *row.Instance.GitPath + ". A new instance needs an ID of its own.")
}

// environment returns the environment that the file belongs to, which is that of the
// cluster whose directory it is in.
func (f *indexing) environment(ctx context.Context, tx *db.Tx) (dbgen.Environment, error) {
	name, _ := clusterOf(f.basePath, f.path)
	cluster, err := tx.FindCluster(ctx, name)
	if errors.Is(err, pgx.ErrNoRows) {
		return dbgen.Environment{}, objection(fmt.Sprintf("There is no cluster %q.", name))
	}
	if err != nil {
		return dbgen.Environment{}, err
	}
	environment, err := tx.FindEnvironment(ctx, f.parsed.Spec.Environment)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return environment, err
	}
	if err != nil || environment.ClusterID != cluster.ID {
		return environment, objection(fmt.Sprintf("The cluster %q has no environment %q.", name, f.parsed.Spec.Environment))
	}
	return environment, nil
}

// lock returns the instance that the file is about, locked. If the Portal does not manage
// it yet, it does so from now on.
func (f *indexing) lock(ctx context.Context, tx *db.Tx, environment dbgen.Environment) (dbgen.Instance, error) {
	id := f.parsed.InstanceID
	known, err := tx.GetInstance(ctx, id)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return dbgen.Instance{}, err
	}
	if exists := err == nil; exists {
		if err := f.requireSame(known.Instance, environment); err != nil {
			return dbgen.Instance{}, err
		}
	}
	if err != nil || !known.Instance.Managed {
		predecessor, err := f.forgetPredecessor(ctx, tx, environment)
		if err != nil {
			return dbgen.Instance{}, err
		}
		row, err := instances.Adopt(ctx, tx, instances.Adoptee{
			ID: id, ClusterID: environment.ClusterID, EnvironmentID: environment.ID, Namespace: f.parsed.Namespace, Name: f.parsed.Name,
			Engine: f.parsed.Engine, Replaces: predecessor,
		})
		if _, isTaken := errors.AsType[*problem.Error](err); isTaken {
			return row, objection("Another managed instance of the cluster has this name, but not this ID.")
		}
		return row, err
	}
	row, err := tx.LockInstance(ctx, id)
	if err != nil {
		return row, err
	}
	isAhead, err := tx.HasMergedSince(ctx, dbgen.HasMergedSinceParams{InstanceID: id, Since: f.startedAt})
	if err == nil && isAhead {
		err = errAhead
	}
	return row, err
}

// forgetPredecessor deals with a file that was about another instance until now, whose ID it
// returns, or "" if there is none. That happens if the instance was deleted and another one got
// its name since the backup from which the database was restored. To tell this from an ID that
// somebody has changed by mistake, the cluster must have the other one as well.
func (f *indexing) forgetPredecessor(ctx context.Context, tx *db.Tx, environment dbgen.Environment) (string, error) {
	id, err := tx.FindInstanceByPath(ctx, f.path)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	// Whoever stores what an Agent reports locks the cluster first too.
	if _, err := tx.LockCluster(ctx, environment.ClusterID); err != nil {
		return "", err
	}
	known, err := tx.GetInstance(ctx, id)
	if err != nil {
		return "", err
	}
	foreign, err := instances.DecodeObserved(known.Instance.ForeignObserved)
	if err != nil || foreign.GetAnnotations()[naming.AnnotationInstanceID] != f.parsed.InstanceID {
		return "", err
	}
	return id, f.remove(ctx, tx, id)
}

// requireSame objects to a file that has the ID of another instance.
func (f *indexing) requireSame(known dbgen.Instance, environment dbgen.Environment) error {
	if known.ClusterID != environment.ClusterID || known.Engine != f.parsed.Engine || known.Namespace != f.parsed.Namespace || known.Name != f.parsed.Name {
		return objection(fmt.Sprintf("The file has the ID of the instance %s in the namespace %s. A new instance needs an ID of its own.",
			known.Name, known.Namespace))
	}
	if !instances.Status(known.Status).IsLive() {
		return objection("The instance with this ID was deleted, or never created. To have a new one, give the file another ID.")
	}
	return nil
}

// update writes what the file says to the instance.
func (f *indexing) update(ctx context.Context, tx *db.Tx, row dbgen.Instance, environment dbgen.Environment) error {
	requested, err := f.requested(ctx, tx, row)
	if err != nil {
		return err
	}
	next, spec := row, *f.parsed.Spec
	if err := instances.SetDesired(ctx, tx, &next, spec); err != nil {
		return err
	}
	next.GitPath, next.GitPresent = &f.path, true
	inputs, err := f.inputs(ctx, tx, row, requested, environment)
	if err != nil {
		return err
	}
	if inputs != nil {
		next.RenderInputs = inputs
	}
	next.ManifestDrift = inputs == nil && !manifest.IsUntouched(f.data)
	if !reflect.DeepEqual(row, next) {
		next.GitCommit = &f.head
	}
	hasChanged := !row.GitPresent || len(instances.Compare(row.DesiredSpec, &spec)) > 0
	if hasChanged && !f.isBeingMerged(requested) {
		change := dbgen.InsertGitChangeParams{Type: instances.TypeUpdate, SpecBefore: row.DesiredSpec, SpecAfter: &spec}
		if !row.GitPresent {
			change.Type, change.SpecBefore = instances.TypeCreate, nil
			// Whatever was going to be deleted is not going to be any more.
			if _, err := tx.SupersedeMergedDeletions(ctx, row.ID); err != nil {
				return err
			}
		}
		if err := f.record(ctx, tx, next, environment, change); err != nil {
			return err
		}
	}
	return instances.SaveDesired(ctx, tx, row, next)
}

// requested returns the change request of the Portal that the file names. It may have been
// edited since. The result is nil if there is none.
func (f *indexing) requested(ctx context.Context, tx *db.Tx, row dbgen.Instance) (*dbgen.ChangeRequest, error) {
	if !isID(f.parsed.ChangeID) {
		return nil, nil //nolint:nilnil // Documented above.
	}
	change, err := tx.FindPortalChange(ctx, dbgen.FindPortalChangeParams{ID: f.parsed.ChangeID, InstanceID: row.ID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil //nolint:nilnil // Documented above.
	}
	return &change, err
}

// isBeingMerged reports whether the file is the work of a change request that the worker
// has not recorded as merged yet, but is about to.
func (f *indexing) isBeingMerged(requested *dbgen.ChangeRequest) bool {
	if requested == nil || requested.SpecAfter == nil {
		return false
	}
	status := Status(requested.Status)
	return !status.isClosed() && status != StatusMerged && len(instances.Compare(requested.SpecAfter, f.parsed.Spec)) == 0
}

// inputs returns what the file was rendered from. It is nil if nothing gives this file:
// somebody has edited it, or it is from a release that wrote files in another way.
func (f *indexing) inputs(
	ctx context.Context, tx *db.Tx, row dbgen.Instance, requested *dbgen.ChangeRequest, environment dbgen.Environment,
) (*manifest.RenderInputs, error) {
	candidates := []*manifest.RenderInputs{row.RenderInputs}
	if requested != nil {
		candidates = append(candidates, requested.RenderInputs)
	}
	current, err := currentInputs(ctx, tx.Queries, environment, *f.parsed.Spec)
	if err != nil {
		return nil, err
	}
	for _, inputs := range append(candidates, current) {
		if inputs != nil && manifest.IsCanonical(f.data, *f.parsed.Spec, inputs.Settings, inputs.Version, f.parsed.Meta()) {
			return inputs, nil
		}
	}
	return nil, nil //nolint:nilnil // Documented above.
}

// record adds what somebody has done in the fleet repository to the history of the
// instance. The worker then finds out when it has arrived in the cluster.
func (f *indexing) record(
	ctx context.Context, tx *db.Tx, instance dbgen.Instance, environment dbgen.Environment, change dbgen.InsertGitChangeParams,
) error {
	change.ID, change.InstanceID, change.MergeCommit = naming.NewID(), instance.ID, f.head
	change.MergePolicy = string(environment.Settings.MergePolicy)
	if err := tx.InsertGitChange(ctx, change); err != nil {
		return err
	}
	entry := audit.Entry{
		Actor: audit.System, Action: "change_request.found_in_git",
		Target:     audit.Target{Type: targetType, ID: change.ID, Name: instance.Name},
		InstanceID: instance.ID, ClusterID: instance.ClusterID,
		Details: []audit.Detail{audit.Value("type", change.Type), audit.Value("commit", f.head)},
	}
	if instance.TeamID != nil {
		entry.TeamID = *instance.TeamID
	}
	if err := audit.Record(ctx, tx, entry); err != nil {
		return err
	}
	if err := instances.AnnounceChange(ctx, tx, instance, change.ID); err != nil {
		return err
	}
	f.log.Info("somebody has changed an instance in the fleet repository", logging.InstanceID(instance.ID),
		logging.ChangeID(change.ID), zap.String("type", change.Type))
	return events.Notify(ctx, tx.Queries, events.ChannelChanges, "")
}

// forget deals with a file that is gone.
func (f *indexing) forget(ctx context.Context) error {
	return f.store.WithTx(ctx, func(tx *db.Tx) error {
		id, err := tx.FindInstanceByPath(ctx, f.path)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		return f.remove(ctx, tx, id)
	})
}

// remove records that the fleet repository does not have an instance any more.
func (f *indexing) remove(ctx context.Context, tx *db.Tx, id string) error {
	row, err := tx.LockInstance(ctx, id)
	if err != nil {
		return err
	}
	isAhead, err := tx.HasMergedSince(ctx, dbgen.HasMergedSinceParams{InstanceID: id, Since: f.startedAt})
	if err != nil {
		return err
	}
	if isAhead {
		return errAhead
	}
	next := row
	next.GitPresent, next.GitCommit, next.ManifestDrift = false, &f.head, false
	// If the Portal was going to delete it, the worker is about to notice.
	isRequested, err := tx.HasOpenDeletion(ctx, id)
	if err != nil {
		return err
	}
	if !isRequested {
		environment, err := tx.GetEnvironment(ctx, *row.EnvironmentID)
		if err != nil {
			return err
		}
		change := dbgen.InsertGitChangeParams{Type: instances.TypeDelete, SpecBefore: row.DesiredSpec}
		if err := f.record(ctx, tx, next, environment, change); err != nil {
			return err
		}
	}
	return instances.SaveDesired(ctx, tx, row, next)
}
