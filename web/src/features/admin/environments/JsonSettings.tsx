import { useState } from 'react';
import Alert from '@mui/material/Alert';
import TextField from '@mui/material/TextField';
import { useFormContext } from 'react-hook-form';
import { FormSection } from '@/components/form/FormSection';
import { toSettings, toSettingsValues, type EnvironmentValues } from './environmentValues';
import { parseSettings } from './settingsDocument';

interface JsonSettingsProps {
  /** Why the text cannot be read, or null if it can. */
  error: string | null;
  onError: (error: string | null) => void;
  /** Whether to show what is wrong with the settings, although nobody has asked yet. */
  hasProblems: boolean;
  /** What the Portal has found wrong, by field of the form. */
  serverErrors: ReadonlyMap<string, string>;
}

const prefix = 'settings.';

/** The settings as one JSON document. Whatever can be read goes into the form at once. */
export function JsonSettings({ error, onError, hasProblems, serverErrors }: JsonSettingsProps) {
  const { formState, getValues, setValue } = useFormContext<EnvironmentValues>();
  const [text, setText] = useState(() =>
    JSON.stringify(toSettings(getValues('settings')), null, 2),
  );
  const problems = new Map([
    ...(hasProblems ? flatten(formState.errors.settings) : []),
    ...[...serverErrors].filter(([name]) => name.startsWith(prefix)),
  ]);
  return (
    <FormSection title="Settings">
      <TextField
        label="Settings as JSON"
        value={text}
        onChange={(event) => {
          setText(event.target.value);
          const { document, error: problem } = parseSettings(event.target.value);
          onError(problem);
          if (document !== null) {
            setValue('settings', toSettingsValues(document), { shouldDirty: true });
          }
        }}
        error={error !== null}
        helperText={error ?? 'What is left out has its default'}
        multiline
        fullWidth
        sx={{
          '& .MuiInputBase-input': { fontFamily: (theme) => theme.typography.fontFamilyCode },
        }}
        slotProps={{
          htmlInput: { spellCheck: false, autoCapitalize: 'off' },
          formHelperText: { sx: { whiteSpace: 'pre-line' } },
        }}
      />
      {[...problems].map(([name, message]) => (
        <Alert key={name} severity="error">
          {`${name.slice(prefix.length)}: ${message}`}
        </Alert>
      ))}
    </FormSection>
  );
}

/** Lists what the rules of the form have found, by the name of the field. */
function flatten(errors: unknown, path = prefix.slice(0, -1)): [string, string][] {
  if (typeof errors !== 'object' || errors === null) {
    return [];
  }
  return 'message' in errors && typeof errors.message === 'string'
    ? [[path, errors.message]]
    : Object.entries(errors).flatMap(([key, error]) => flatten(error, `${path}.${key}`));
}
