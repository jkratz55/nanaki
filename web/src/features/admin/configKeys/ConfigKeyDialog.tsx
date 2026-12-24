import { useMemo } from 'react';
import { createConfigKey, updateConfigKey, type ConfigKey } from '@/api/generated';
import { queryKeys } from '@/api/queryKeys';
import { FormDialog } from '@/components/form/FormDialog';
import { useAfterChange } from '@/components/useAfterChange';
import { changedFields } from '@/lib/changedFields';
import { ConfigKeyFields } from './ConfigKeyFields';
import { configKeySchema, configKeyValues, toConfigKeyRequest } from './configKeyValues';

interface ConfigKeyDialogProps {
  /** The one to change. Without it, a new one is created. */
  configKey: ConfigKey | undefined;
  isOpen: boolean;
  onClose: () => void;
}

/** Allows a setting of an engine or changes the limits for one. */
export function ConfigKeyDialog({ configKey, isOpen, onClose }: ConfigKeyDialogProps) {
  const afterChange = useAfterChange();
  const isEdit = configKey !== undefined;
  const initial = useMemo(() => configKeyValues(configKey), [configKey]);
  const before = isEdit ? initial : undefined;
  const schema = useMemo(() => configKeySchema(before), [before]);
  return (
    <FormDialog
      isOpen={isOpen}
      onClose={onClose}
      title={isEdit ? `Edit ${configKey.key}` : 'Allow a setting'}
      action={isEdit ? 'Save' : 'Allow setting'}
      schema={schema}
      initial={initial}
      isEdit={isEdit}
      send={(values, begun) => {
        const request = toConfigKeyRequest(values);
        return isEdit
          ? updateConfigKey({
              path: { id: configKey.id },
              body: changedFields(toConfigKeyRequest(begun), request),
            })
          : createConfigKey({ body: request });
      }}
      onSaved={({ key }) => {
        afterChange(`Saved the setting ${key}`, [
          queryKeys.admin.configKeys.all,
          queryKeys.catalog.configKeys,
        ]);
      }}
    >
      <ConfigKeyFields before={before} />
    </FormDialog>
  );
}
