import { useMemo } from 'react';
import { z } from 'zod';
import { createVersion, updateVersion, type Version } from '@/api/generated';
import { queryKeys } from '@/api/queryKeys';
import { engineNames } from '@/components/engineNames';
import { ChoiceField } from '@/components/form/ChoiceField';
import { FormDialog } from '@/components/form/FormDialog';
import { SwitchField } from '@/components/form/SwitchField';
import { TextInput } from '@/components/form/TextInput';
import { statuses } from '@/components/statuses';
import { useAfterChange } from '@/components/useAfterChange';
import { changedFields } from '@/lib/changedFields';
import { requiredText, text } from '@/lib/fieldRules';
import { engineChoices } from '../engineFilter';

interface VersionDialogProps {
  /** The one to change. Without it, a new one is created. */
  version: Version | undefined;
  isOpen: boolean;
  onClose: () => void;
}

const maxImageLength = 500;
const maxNoteLength = 2000;
const versionPattern = /^(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)(-[\dA-Za-z.-]+)?$/;
const imagePattern = /^[^@\s]+:[^@:/\s]+$/;

const schema = z
  .object({
    engine: z.enum(['redis', 'dragonfly']),
    version: z
      .string()
      .refine((version) => versionPattern.test(version.trim()), 'Must be like 8.12.2'),
    image: requiredText(maxImageLength, 'Enter an image').refine(
      (image) => imagePattern.test(image.trim()),
      'Must be a repository and a tag, such as redis:8.12.2-alpine',
    ),
    status: z.enum(['active', 'deprecated', 'disabled']),
    isDefault: z.boolean(),
    notes: text(maxNoteLength),
    licenseNote: text(maxNoteLength),
    countsTowardVcpuLimit: z.boolean(),
  })
  .refine(({ isDefault, status }) => !isDefault || status === 'active', {
    path: ['isDefault'],
    error: 'Only an active version can be the default. Make another one the default first.',
  });

type VersionValues = z.infer<typeof schema>;

/** Adds a version of an engine or changes one. */
export function VersionDialog({ version, isOpen, onClose }: VersionDialogProps) {
  const afterChange = useAfterChange();
  const initial = useMemo(() => valuesOf(version), [version]);
  const isEdit = version !== undefined;
  return (
    <FormDialog
      isOpen={isOpen}
      onClose={onClose}
      title={isEdit ? `Edit ${engineNames[version.engine]} ${version.version}` : 'New version'}
      action={isEdit ? 'Save' : 'Add version'}
      schema={schema}
      initial={initial}
      isEdit={isEdit}
      send={(values, before) =>
        isEdit
          ? updateVersion({ path: { id: version.id }, body: changedFields(before, values) })
          : createVersion({ body: values })
      }
      onSaved={(saved) => {
        afterChange(`${isEdit ? 'Saved' : 'Added'} ${engineNames[saved.engine]} ${saved.version}`, [
          queryKeys.admin.versions.all,
          queryKeys.catalog.versions,
          queryKeys.admin.license,
        ]);
      }}
    >
      <ChoiceField<VersionValues>
        name="engine"
        label="Engine"
        choices={engineChoices}
        isDisabled={isEdit}
      />
      <TextInput<VersionValues>
        name="version"
        label="Version"
        placeholder="8.12.2"
        isDisabled={isEdit}
        hasFocus={!isEdit}
        {...(isEdit && { helperText: 'Engine and version cannot be changed' })}
      />
      <TextInput<VersionValues>
        name="image"
        label="Image"
        isCode
        helperText="Repository and tag, without a digest. Fixed as long as an instance has this version."
      />
      <ChoiceField<VersionValues>
        name="status"
        label="Status"
        helperText="Only an active version can be chosen. Instances keep a deprecated one, but have to leave a disabled one with their next change."
        choices={(['active', 'deprecated', 'disabled'] as const).map((status) => ({
          value: status,
          label: statuses[status].label,
        }))}
      />
      <SwitchField<VersionValues>
        name="isDefault"
        label="Default"
        helperText="Suggested for new instances, instead of the present default of the engine"
      />
      <TextInput<VersionValues>
        name="notes"
        label="Notes (optional)"
        isMultiline
        helperText="Such as why it is deprecated"
      />
      <TextInput<VersionValues>
        name="licenseNote"
        label="License (optional)"
        placeholder="RSALv2 / SSPLv1 / AGPLv3"
      />
      <SwitchField<VersionValues>
        name="countsTowardVcpuLimit"
        label="Counts toward the vCPU limit"
        helperText="For versions of Dragonfly whose license limits the vCPUs in production, which are 2.1 and later"
      />
    </FormDialog>
  );
}

function valuesOf(version: Version | undefined): VersionValues {
  return {
    engine: version?.engine ?? 'redis',
    version: version?.version ?? '',
    image: version?.image ?? '',
    status: version?.status ?? 'active',
    isDefault: version?.isDefault ?? false,
    notes: version?.notes ?? '',
    licenseNote: version?.licenseNote ?? '',
    countsTowardVcpuLimit: version?.countsTowardVcpuLimit ?? false,
  };
}
