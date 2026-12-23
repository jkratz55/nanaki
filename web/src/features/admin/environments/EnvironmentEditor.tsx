import { useMemo, useState } from 'react';
import Alert from '@mui/material/Alert';
import Button from '@mui/material/Button';
import Stack from '@mui/material/Stack';
import type { Environment } from '@/api/generated';
import { PageHeader } from '@/components/PageHeader';
import { StatusChip } from '@/components/StatusChip';
import { EnvironmentForm } from './EnvironmentForm';
import { environmentValues } from './environmentValues';

interface EnvironmentEditorProps {
  /** What the environment is like now. */
  environment: Environment;
}

/** Changes an existing environment. */
export function EnvironmentEditor({ environment }: EnvironmentEditorProps) {
  // Somebody else may change it meanwhile. The user decides when to begin again.
  const [base, setBase] = useState(environment);
  const [revision, setRevision] = useState(0);
  const initial = useMemo(() => environmentValues(base), [base]);
  const isOutdated = Date.parse(environment.updatedAt) > Date.parse(base.updatedAt);
  const beginAgain = (current: Environment) => {
    setBase(current);
    setRevision(revision + 1);
  };
  return (
    <>
      <PageHeader
        title={base.displayName}
        breadcrumbs={[{ label: 'Environments', to: '/admin/environments' }]}
      >
        {!base.active && <StatusChip status="inactive" />}
      </PageHeader>
      <Stack sx={{ gap: 2 }}>
        <Alert severity="info">
          Changes apply to an instance the next time that it is created or changed. They never
          rewrite what is already in Git.
        </Alert>
        {isOutdated && (
          <Alert
            severity="warning"
            action={
              <Button
                color="inherit"
                size="small"
                onClick={() => {
                  beginAgain(environment);
                }}
              >
                Reload
              </Button>
            }
          >
            Somebody has changed this environment meanwhile. Saving would undo that.
          </Alert>
        )}
        <EnvironmentForm key={revision} environment={base} initial={initial} onSaved={beginAgain} />
      </Stack>
    </>
  );
}
