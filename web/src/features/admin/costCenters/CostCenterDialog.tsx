import { useMemo } from 'react';
import { z } from 'zod';
import { createCostCenter, updateCostCenter, type CostCenter } from '@/api/generated';
import { queryKeys } from '@/api/queryKeys';
import { FormDialog } from '@/components/form/FormDialog';
import { SwitchField } from '@/components/form/SwitchField';
import { TextInput } from '@/components/form/TextInput';
import { useAfterChange } from '@/components/useAfterChange';
import { changedFields } from '@/lib/changedFields';
import { displayName } from '@/lib/fieldRules';

interface CostCenterDialogProps {
  /** The one to change. Without it, a new one is created. */
  costCenter: CostCenter | undefined;
  isOpen: boolean;
  onClose: () => void;
}

const codePattern = /^[A-Za-z\d]([A-Za-z\d._-]{0,61}[A-Za-z\d])?$/;

const schema = z.object({
  code: z
    .string()
    .refine(
      (code) => codePattern.test(code.trim()),
      '1 to 63 letters, digits, dots, underscores and hyphens, beginning and ending with a letter or digit',
    ),
  name: displayName(),
  active: z.boolean(),
});

type CostCenterValues = z.infer<typeof schema>;

/** Creates a cost center or changes one. */
export function CostCenterDialog({ costCenter, isOpen, onClose }: CostCenterDialogProps) {
  const afterChange = useAfterChange();
  const initial = useMemo<CostCenterValues>(
    () => ({
      code: costCenter?.code ?? '',
      name: costCenter?.name ?? '',
      active: costCenter?.active ?? true,
    }),
    [costCenter],
  );
  const isEdit = costCenter !== undefined;
  return (
    <FormDialog
      isOpen={isOpen}
      onClose={onClose}
      title={isEdit ? `Edit ${costCenter.code}` : 'New cost center'}
      action={isEdit ? 'Save' : 'Create cost center'}
      schema={schema}
      initial={initial}
      isEdit={isEdit}
      send={(values, before) =>
        isEdit
          ? updateCostCenter({ path: { id: costCenter.id }, body: changedFields(before, values) })
          : createCostCenter({ body: values })
      }
      onSaved={({ code }) => {
        afterChange(`${isEdit ? 'Saved' : 'Created'} the cost center ${code}`, [
          queryKeys.admin.costCenters.all,
          queryKeys.catalog.costCenters,
          queryKeys.teams.all,
          queryKeys.instances.all,
        ]);
      }}
    >
      <TextInput<CostCenterValues>
        name="code"
        label="Code"
        isCode
        isDisabled={isEdit}
        hasFocus={!isEdit}
        helperText={
          isEdit
            ? 'Cannot be changed, because it is a label of all pods'
            : 'Such as CC-4411. It becomes a label of all pods and cannot be changed later.'
        }
      />
      <TextInput<CostCenterValues> name="name" label="Name" hasFocus={isEdit} />
      <SwitchField<CostCenterValues>
        name="active"
        label="Active"
        helperText="Only an active cost center can be chosen. Instances that have it already keep it."
      />
    </FormDialog>
  );
}
