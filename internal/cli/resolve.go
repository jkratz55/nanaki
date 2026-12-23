package cli

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"github.com/jkratz55/nanaki/internal/cli/apiclient"
	"github.com/jkratz55/nanaki/internal/cli/portal"
)

// instanceAnswer is an instance as the Portal describes it.
type instanceAnswer = portal.Answer[apiclient.InstanceDetail]

// findInstance returns the instance that a user means by <environment>/<name>, <name> or an
// ID (SPEC §16.2). Names have to be exact, so that nothing happens to another instance.
func findInstance(ctx context.Context, client *portal.Client, reference string) (instanceAnswer, error) {
	if id, err := uuid.Parse(reference); err == nil {
		return portal.Read[apiclient.InstanceDetail](client.GetInstance(ctx, id))
	}
	environment, name, hasEnvironment := strings.Cut(reference, "/")
	if !hasEnvironment {
		environment, name = "", reference
	}
	if name == "" || hasEnvironment && environment == "" {
		return instanceAnswer{}, &usageError{reason: fmt.Sprintf("%q is not <environment>/<name>, <name> or an ID", reference)}
	}
	size := portal.PageSize
	query := &apiclient.ListInstancesParams{Name: &name, PageSize: &size}
	if hasEnvironment {
		query.Environment = &environment
	}
	found, err := portal.Read[apiclient.InstanceList](client.ListInstances(ctx, query))
	if err != nil {
		return instanceAnswer{}, err
	}
	switch items := found.Value.Items; len(items) {
	case 0:
		return instanceAnswer{}, &notFoundError{reason: fmt.Sprintf("there is no instance %q that you can see", reference)}
	case 1:
		return portal.Read[apiclient.InstanceDetail](client.GetInstance(ctx, items[0].ID))
	default:
		return instanceAnswer{}, &usageError{reason: describeAmbiguity(reference, items)}
	}
}

func describeAmbiguity(reference string, items []apiclient.InstanceSummary) string {
	lines := make([]string, len(items))
	for i, item := range items {
		origin := "managed"
		if !item.Managed {
			origin = "unmanaged"
		}
		lines[i] = fmt.Sprintf("%s (%s, %s, namespace %s in cluster %s)", item.ID, referenceTo(item.Environment, item.Name), origin,
			item.Namespace, item.Cluster.Name)
	}
	return fmt.Sprintf("%q could be any of these, so use the ID: %s", reference, strings.Join(lines, "; "))
}

// referenceTo returns how to refer to an instance.
func referenceTo(environment *apiclient.InstanceEnvironment, name string) string {
	if environment == nil {
		return name
	}
	return environment.Name + "/" + name
}

// parseID reads the ID of a change request or an operation.
func parseID(text string) (apiclient.ID, error) {
	id, err := uuid.Parse(text)
	if err != nil {
		return id, &usageError{reason: fmt.Sprintf("%q is not an ID", text)}
	}
	return id, nil
}
