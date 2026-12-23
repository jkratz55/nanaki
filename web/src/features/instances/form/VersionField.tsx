import type { Engine } from '@/api/generated';
import { ChoiceField } from '@/components/form/ChoiceField';
import { activeVersions } from './formCatalog';
import { useInstanceForm } from './InstanceFormContext';
import type { InstanceValues } from './instanceValues';
import { useInstanceField } from './useInstanceField';

interface VersionFieldProps {
  engine: Engine;
}

const byNumber = new Intl.Collator('en', { numeric: true });

/** The version of the engine. An existing instance can only be upgraded. */
export function VersionField({ engine }: VersionFieldProps) {
  const { catalog, before } = useInstanceForm();
  const { field } = useInstanceField('version');
  const versions = activeVersions(catalog, engine).filter(
    ({ version }) => before === undefined || byNumber.compare(version, before.version) > 0,
  );
  const choices = versions.map(({ version, isDefault }) => ({
    value: version,
    label: isDefault ? `${version} (recommended)` : version,
  }));
  if (before !== undefined) {
    choices.unshift({ value: before.version, label: `${before.version} (now)` });
  }
  const chosen = catalog.versions.find(
    (entry) => entry.engine === engine && entry.version === field.value,
  );
  return (
    <ChoiceField<InstanceValues>
      name="version"
      label="Version"
      choices={choices}
      helperText={chosen?.licenseNote ?? ''}
    />
  );
}
