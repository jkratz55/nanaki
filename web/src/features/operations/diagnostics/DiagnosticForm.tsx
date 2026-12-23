import { useState } from 'react';
import PlayArrow from '@mui/icons-material/PlayArrow';
import Button from '@mui/material/Button';
import Checkbox from '@mui/material/Checkbox';
import FormControlLabel from '@mui/material/FormControlLabel';
import Stack from '@mui/material/Stack';
import TextField from '@mui/material/TextField';
import type { DiagnosticKind, InstanceDetail, Operation } from '@/api/generated';
import { useNotify } from '@/components/useNotify';
import { useStartOperation } from '../hooks/useStartOperation';
import {
  defaultValues,
  fieldsOf,
  isCount,
  limits,
  toParams,
  type DiagnosticValues,
} from './diagnosticParams';
import { PodField } from './PodField';

interface DiagnosticFormProps {
  instance: InstanceDetail;
  kind: DiagnosticKind;
  onStarted: (operation: Operation) => void;
}

const numberFields = [
  { name: 'count', label: 'Entries' },
  { name: 'tailLines', label: 'Lines' },
] as const;

const textFields = [
  { name: 'event', label: 'History of event (optional)', placeholder: 'fork' },
  { name: 'container', label: 'Container (optional)', placeholder: 'The main one' },
] as const;

/** What to look at, and the button that does it. */
export function DiagnosticForm({ instance, kind, onStarted }: DiagnosticFormProps) {
  const pods = instance.pods.filter(({ component }) => kind === 'logs' || component === 'engine');
  const [values, setValues] = useState<DiagnosticValues>({
    ...defaultValues,
    // There is no log of all pods.
    pod: kind === 'logs' ? (pods[0]?.name ?? '') : '',
  });
  const notify = useNotify();
  const start = useStartOperation(instance.id);
  const fields = fieldsOf[kind];
  const params = toParams(kind, values);
  const change = (changed: Partial<DiagnosticValues>) => {
    setValues({ ...values, ...changed });
  };
  return (
    <Stack
      component="form"
      aria-label="Diagnostic"
      direction="row"
      noValidate
      onSubmit={(event) => {
        event.preventDefault();
        if (params !== null) {
          start.mutate(
            { kind: 'diagnostic', params },
            { onSuccess: onStarted, onError: notify.failure },
          );
        }
      }}
      sx={{ flexWrap: 'wrap', alignItems: 'flex-start', gap: 2 }}
    >
      {fields.includes('pod') && (
        <PodField
          pods={pods}
          isRequired={kind === 'logs'}
          value={values.pod}
          onChange={(pod) => {
            change({ pod });
          }}
        />
      )}
      {textFields
        .filter(({ name }) => fields.includes(name))
        .map(({ name, label, placeholder }) => (
          <TextField
            key={name}
            label={label}
            placeholder={placeholder}
            value={values[name]}
            onChange={(event) => {
              change({ [name]: event.target.value });
            }}
            slotProps={{ inputLabel: { shrink: true }, htmlInput: { maxLength: 63 } }}
          />
        ))}
      {numberFields
        .filter(({ name }) => fields.includes(name))
        .map(({ name, label }) => {
          const isValid = isCount(values[name], limits[name]);
          return (
            <TextField
              key={name}
              type="number"
              label={label}
              value={values[name]}
              error={!isValid}
              helperText={isValid ? undefined : `From 1 to ${limits[name]}`}
              onChange={(event) => {
                change({ [name]: event.target.value });
              }}
              slotProps={{ htmlInput: { min: 1, max: limits[name], step: 1 } }}
              sx={{ width: (theme) => theme.spacing(16) }}
            />
          );
        })}
      {fields.includes('previous') && (
        <FormControlLabel
          label="Before the last restart"
          control={
            <Checkbox
              checked={values.previous}
              onChange={(event) => {
                change({ previous: event.target.checked });
              }}
            />
          }
        />
      )}
      <Button
        type="submit"
        variant="contained"
        startIcon={<PlayArrow />}
        loading={start.isPending}
        loadingPosition="start"
        disabled={params === null || !instance.permissions.operate}
      >
        Run
      </Button>
    </Stack>
  );
}
