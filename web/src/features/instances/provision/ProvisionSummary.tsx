import type { ReactNode } from 'react';
import Alert from '@mui/material/Alert';
import Card from '@mui/material/Card';
import CardContent from '@mui/material/CardContent';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import type { DerivedSpec, Engine } from '@/api/generated';
import { KeyValueGrid } from '@/components/KeyValueGrid';
import { summaryItems } from './summaryItems';

interface ProvisionSummaryProps {
  engine: Engine;
  /** The endpoints contain it, so they are not shown before it is entered. */
  name: string;
  /** What the Portal makes of the request, or null as long as too much is missing. */
  derived: DerivedSpec | null;
  /** Whether the user has changed something about which the Portal has not answered yet. */
  isOutdated: boolean;
  /** Problems and the button. */
  children: ReactNode;
}

/** Shows what the user is about to get, and what happens next. */
export function ProvisionSummary({
  engine,
  name,
  derived,
  isOutdated,
  children,
}: ProvisionSummaryProps) {
  return (
    <Card
      component="section"
      aria-label="Summary"
      aria-busy={isOutdated}
      sx={{ position: { md: 'sticky' }, top: (theme) => theme.spacing(11) }}
    >
      <CardContent>
        <Typography component="h2" variant="subtitle1" sx={{ mb: 1.5 }}>
          Summary
        </Typography>
        <Stack sx={{ gap: 2 }}>
          {derived === null ? (
            <Typography variant="body2" color="textSecondary">
              Choose an environment, a team, a cost center and the size to see what you will get.
            </Typography>
          ) : (
            <>
              <KeyValueGrid items={summaryItems(engine, derived)} />
              {name !== '' && <Endpoints derived={derived} />}
              <Alert severity="info">{nextStep[derived.mergePolicy]}</Alert>
            </>
          )}
          {children}
        </Stack>
      </CardContent>
    </Card>
  );
}

const nextStep = {
  auto: 'A pull request will be opened and merged automatically.',
  approval: 'A pull request will be opened and must be approved before it is applied.',
};

function Endpoints({ derived }: { derived: DerivedSpec }) {
  const { primary, readOnly } = derived.endpoints;
  return (
    <KeyValueGrid
      items={[
        { label: 'Primary', value: <code>{primary}</code> },
        ...(readOnly === null ? [] : [{ label: 'Read-only', value: <code>{readOnly}</code> }]),
      ]}
    />
  );
}
