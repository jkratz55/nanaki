package cli

import (
	"cmp"
	"context"
	"errors"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/jkratz55/nanaki/internal/cli/apiclient"
	"github.com/jkratz55/nanaki/internal/cli/output"
	"github.com/jkratz55/nanaki/internal/cli/portal"
)

func newInstanceUpdateCommand(a *app) *cobra.Command {
	wanted := &updateFlags{}
	command := &cobra.Command{
		Use:   "update <instance>",
		Short: "Change an instance",
		Long: "Change an instance. What is going to change, and what that means for clients, is shown first.\n\n" +
			"--yes skips the question, but none of the acknowledgements.",
		Example: "  nanaki instance update prod/orders-cache --memory 8Gi --config maxmemory-policy=allkeys-lfu",
		Args:    cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, arguments []string) error {
			wanted.isSet = command.Flags().Changed
			return updateInstance(command.Context(), a, arguments[0], *wanted)
		},
	}
	wanted.addTo(command)
	return command
}

func updateInstance(ctx context.Context, a *app, reference string, wanted updateFlags) error {
	if !wanted.isAnySet() {
		return &usageError{reason: "say what to change", command: "nanaki instance update"}
	}
	client, err := a.portal()
	if err != nil {
		return err
	}
	instance, err := findInstance(ctx, client, reference)
	if err != nil {
		return err
	}
	// Nothing is desired of an instance that Nanaki does not manage. The Portal refuses to
	// change it, and says so better.
	spec := cmp.Or(instance.Value.DesiredSpec, &apiclient.InstanceSpec{})
	request, changes, err := wanted.plan(*spec)
	if err != nil {
		return err
	}
	if err := addOwners(ctx, client, &request, *spec, wanted); err != nil {
		return err
	}
	validation, err := portal.Read[apiclient.ValidationResult](client.ValidateInstanceUpdate(ctx, instance.Value.ID, request))
	if err != nil {
		return err
	}
	if !validation.Value.Valid {
		return &invalidError{reason: "the change is not possible", fields: validation.Value.Fields}
	}
	if len(changes) == 0 && !wanted.isOverwriting {
		a.note("Nothing to change: the instance is like this already.")
		return a.print(instance.Raw, func(*output.Printer) {})
	}
	if err := agree(ctx, a, instance.Value, changes, validation.Value, wanted); err != nil {
		return err
	}
	changed, err := portal.Read[apiclient.InstanceChange](client.UpdateInstance(ctx, instance.Value.ID,
		&apiclient.UpdateInstanceParams{IfMatch: instance.Value.DesiredSpecEtag}, request))
	if err != nil {
		if portal.CodeOf(err) == apiclient.ErrorCodePreconditionFailed {
			return errors.New("somebody else has changed the instance in the meantime: look at it and try again")
		}
		return err
	}
	return finishChange(ctx, a, client, changed, wanted.waitFlags)
}

// addOwners completes the request with the IDs of a new team and a new cost center.
func addOwners(
	ctx context.Context, client *portal.Client, request *apiclient.UpdateInstanceRequest, spec apiclient.InstanceSpec, wanted updateFlags,
) error {
	if wanted.isSet("team") && wanted.team != spec.Team {
		id, err := teamID(ctx, client, wanted.team)
		if err != nil {
			return err
		}
		request.TeamID = &id
	}
	if wanted.isSet("cost-center") && wanted.costCenter != spec.CostCenter {
		id, err := costCenterID(ctx, client, wanted.costCenter)
		if err != nil {
			return err
		}
		request.CostCenterID = &id
	}
	return nil
}

// agree shows what is going to happen and asks whether that is wanted. Some consequences
// need more than a yes: a script with --yes must not run into them by accident.
func agree(
	ctx context.Context, a *app, instance apiclient.InstanceDetail, changes []difference, validation apiclient.ValidationResult, wanted updateFlags,
) error {
	a.note("Changes of %s:", referenceTo(instance.Environment, instance.Name))
	for _, change := range changes {
		a.note("  %s", change)
	}
	noteWarnings(a, validation.Warnings)
	if validation.Derived != nil {
		if len(validation.Derived.Changes) > 0 {
			a.note("What this means:")
		}
		for _, consequence := range validation.Derived.Changes {
			a.note("  %s", consequence.Message)
		}
		for _, consequence := range validation.Derived.Changes {
			if flag := wanted.missingAcknowledgement(consequence.Code); flag != "" {
				return &invalidError{
					reason: "the change needs an acknowledgement",
					fields: []apiclient.FieldError{{Field: flag, Message: "add this flag if that is what you want"}},
				}
			}
		}
		if validation.Derived.MergePolicy == apiclient.MergePolicyApproval {
			a.note("Platform Engineering has to approve the change.")
		}
	}
	if wanted.isAgreed {
		return nil
	}
	return a.confirm(ctx, fmt.Sprintf("Change %s?", instance.Name))
}
