import { useMemo } from 'react';
import { useNavigate } from 'react-router';
import { z } from 'zod';
import { createCluster, updateCluster, type Cluster } from '@/api/generated';
import { queryKeys } from '@/api/queryKeys';
import { FormDialog } from '@/components/form/FormDialog';
import { TextInput } from '@/components/form/TextInput';
import { useAfterChange } from '@/components/useAfterChange';
import { changedFields } from '@/lib/changedFields';
import { displayName, slug, text } from '@/lib/fieldRules';

interface ClusterDialogProps {
  /** The one to change. Without it, a new one is created. */
  cluster?: Cluster;
  isOpen: boolean;
  onClose: () => void;
}

const maxDescriptionLength = 500;

const schema = z.object({
  displayName: displayName(),
  name: slug('Enter an identifier'),
  description: text(maxDescriptionLength),
});

type ClusterValues = z.infer<typeof schema>;

/** Adds a cluster or changes how one is described. */
export function ClusterDialog({ cluster, isOpen, onClose }: ClusterDialogProps) {
  const afterChange = useAfterChange();
  const navigate = useNavigate();
  const isEdit = cluster !== undefined;
  const initial = useMemo<ClusterValues>(
    () => ({
      displayName: cluster?.displayName ?? '',
      name: cluster?.name ?? '',
      description: cluster?.description ?? '',
    }),
    [cluster],
  );
  return (
    <FormDialog
      isOpen={isOpen}
      onClose={onClose}
      title={isEdit ? `Edit ${cluster.displayName}` : 'New cluster'}
      action={isEdit ? 'Save' : 'Add cluster'}
      schema={schema}
      initial={initial}
      isEdit={isEdit}
      send={(values, before) =>
        isEdit
          ? updateCluster({ path: { id: cluster.id }, body: changedFields(before, values) })
          : createCluster({ body: values })
      }
      onSaved={(saved) => {
        afterChange(`${isEdit ? 'Saved' : 'Added'} the cluster ${saved.displayName}`, [
          queryKeys.clusters.all,
          queryKeys.instances.all,
        ]);
        if (!isEdit) {
          // The next step is a token for its Agent.
          void navigate(`/admin/clusters/${saved.id}`);
        }
      }}
    >
      <TextInput<ClusterValues> name="displayName" label="Name" hasFocus />
      <TextInput<ClusterValues>
        name="name"
        label="Identifier"
        isCode
        isDisabled={isEdit}
        helperText={
          isEdit
            ? 'Cannot be changed'
            : 'Such as prod-eastus2. It is the directory of the cluster in the fleet repository and cannot be changed later.'
        }
      />
      <TextInput<ClusterValues> name="description" label="Description (optional)" isMultiline />
    </FormDialog>
  );
}
