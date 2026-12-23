import Alert from '@mui/material/Alert';
import LinearProgress from '@mui/material/LinearProgress';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import type { DragonflyLicense } from '@/api/generated';
import { DetailCard } from '@/components/DetailCard';
import { formatCount } from '@/lib/format';

interface UsageCardProps {
  license: DragonflyLicense;
}

/** How many vCPUs are used, compared with the limit. */
export function UsageCard({ license }: UsageCardProps) {
  const { limit, used, reserved, enforced } = license;
  const total = used + reserved;
  const isLimited = limit > 0;
  const summary = isLimited
    ? `${used} of ${limit} vCPUs used`
    : formatCount(used, 'vCPU') + ' used';
  return (
    <DetailCard title="Usage">
      <Stack sx={{ gap: 2 }}>
        <Typography variant="h5" component="p">
          {summary}
        </Typography>
        {isLimited && (
          <LinearProgress
            variant="buffer"
            value={toPercent(used, limit)}
            valueBuffer={toPercent(total, limit)}
            color={total > limit ? 'error' : 'primary'}
            aria-label="vCPUs used"
            aria-valuetext={summary}
            // Moving dots would say that something is still loading.
            sx={{ bgcolor: 'action.selected', '& .MuiLinearProgress-dashed': { display: 'none' } }}
          />
        )}
        {reserved > 0 && (
          <Typography variant="body2">
            {`${formatCount(reserved, 'more vCPU')} needed by changes that are not merged yet`}
          </Typography>
        )}
        {isLimited && total > limit && (
          <Alert severity="error">
            {enforced
              ? 'This is more than the license allows for free. Nothing that needs more vCPUs can be provisioned.'
              : 'This is more than the license allows for free.'}
          </Alert>
        )}
        <Typography variant="body2" color="textSecondary">
          From version 2.1, Dragonfly may be used for free in production only up to a number of
          vCPUs. An instance uses as many as it has shards, times its pods.{' '}
          {describeLimit(isLimited, enforced)}
        </Typography>
      </Stack>
    </DetailCard>
  );
}

function toPercent(part: number, whole: number): number {
  return Math.min(100, (part / whole) * 100);
}

function describeLimit(isLimited: boolean, enforced: boolean): string {
  if (!isLimited) {
    return 'The Portal is configured not to limit them.';
  }
  return enforced
    ? 'The Portal refuses changes that exceed the limit.'
    : 'The Portal only warns about changes that exceed the limit.';
}
