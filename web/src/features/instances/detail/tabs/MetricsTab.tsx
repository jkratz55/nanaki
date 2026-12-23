import OpenInNew from '@mui/icons-material/OpenInNew';
import ShowChart from '@mui/icons-material/ShowChart';
import Button from '@mui/material/Button';
import Grid from '@mui/material/Grid';
import Skeleton from '@mui/material/Skeleton';
import Stack from '@mui/material/Stack';
import ToggleButton from '@mui/material/ToggleButton';
import ToggleButtonGroup from '@mui/material/ToggleButtonGroup';
import Typography from '@mui/material/Typography';
import { useSearchParams } from 'react-router';
import type { InstanceDetail } from '@/api/generated';
import { EmptyState } from '@/components/EmptyState';
import { QueryBoundary } from '@/components/QueryBoundary';
import { useInstanceMetrics } from '../../hooks/useInstanceMetrics';
import { availabilityChart, charts, isWithoutSamples } from '../metrics/charts';
import { MetricCard } from '../metrics/MetricCard';
import { parseRange, ranges, type MetricsRange } from '../metrics/ranges';

interface MetricsTabProps {
  instance: InstanceDetail;
}

/** How the instance has been doing. The address says how far back. */
export function MetricsTab({ instance }: MetricsTabProps) {
  const [params, setParams] = useSearchParams();
  const range = parseRange(params.get('range'));
  const metrics = useInstanceMetrics(instance.id, range);
  const { grafana } = instance.links;
  return (
    <>
      <Stack direction="row" sx={{ flexWrap: 'wrap', alignItems: 'center', gap: 2, mb: 2 }}>
        <ToggleButtonGroup
          exclusive
          size="small"
          aria-label="Time range"
          value={range}
          onChange={(_, next: MetricsRange | null) => {
            // Null if the user presses what is chosen already.
            if (next !== null) {
              setParams(
                { tab: 'metrics', range: next },
                { replace: true, preventScrollReset: true },
              );
            }
          }}
        >
          {ranges.map(({ value, label }) => (
            <ToggleButton key={value} value={value} sx={{ textTransform: 'none' }}>
              {label}
            </ToggleButton>
          ))}
        </ToggleButtonGroup>
        <Typography variant="caption" color="textSecondary">
          Times are in UTC
        </Typography>
        {grafana !== null && (
          <Button
            href={grafana}
            target="_blank"
            rel="noopener"
            startIcon={<OpenInNew />}
            sx={{ ml: 'auto' }}
          >
            Open in Grafana
          </Button>
        )}
      </Stack>
      <QueryBoundary
        query={metrics}
        skeleton={<Skeleton variant="rounded" sx={{ height: (theme) => theme.spacing(40) }} />}
      >
        {(data) =>
          isWithoutSamples(data) ? (
            <EmptyState
              icon={<ShowChart />}
              title="Nothing was measured in this time"
              description={explainNothing(data.stepSeconds)}
            />
          ) : (
            <Grid container spacing={2} aria-busy={metrics.isPlaceholderData}>
              <Grid size={12}>
                <MetricCard chart={availabilityChart} metrics={data} />
              </Grid>
              {charts.map((chart) => (
                <Grid key={chart.title} size={{ xs: 12, md: 6, xl: 4 }}>
                  <MetricCard chart={chart} metrics={data} />
                </Grid>
              ))}
            </Grid>
          )
        }
      </QueryBoundary>
    </>
  );
}

/** Only complete steps are shown, so a new instance is missing from a long range at first. */
function explainNothing(stepSeconds: number): string {
  const always =
    'Nanaki measures every instance twice a minute, as long as its cluster is connected.';
  const minutes = stepSeconds / 60;
  return minutes > 1
    ? `${always} In this range, a new instance appears after up to ${minutes} minutes.`
    : always;
}
