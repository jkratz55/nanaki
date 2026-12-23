import Box from '@mui/material/Box';
import { useTheme } from '@mui/material/styles';
import Typography from '@mui/material/Typography';
import { LineChart } from '@mui/x-charts/LineChart';
import { binaryTicks } from '@/lib/binaryTicks';

/** Values that are shown as a line. */
export interface ChartSeries {
  label: string;
  /** A value for each time; null where nothing was measured. */
  values: readonly (number | null)[];
  /** Whether it is what the others must not exceed. It is dashed and has no colour. */
  isLimit?: boolean;
}

interface TimeSeriesChartProps {
  title: string;
  /** Unix seconds, as the API returns them. */
  timestamps: readonly number[];
  /** At most two besides a limit: there are no more colours. */
  series: readonly ChartSeries[];
  /** Writes a value for the axis and the tooltip, with its unit. */
  formatValue: (value: number) => string;
  /**
   * What the values are, if not just any numbers: bytes, a number of things, or a part of a
   * whole. The axis has lines where people expect them.
   */
  kind?: 'bytes' | 'count' | 'fraction';
  /** Whether a value holds until the next one, instead of moving towards it. */
  isStepped?: boolean;
}

const height = 240;
const secondsPerDay = 86_400;
const clock = { hour: '2-digit', minute: '2-digit', hourCycle: 'h23', timeZone: 'UTC' } as const;
const date = { month: 'short', day: 'numeric', timeZone: 'UTC' } as const;
const time = new Intl.DateTimeFormat('en', clock);
const day = new Intl.DateTimeFormat('en', date);
const dayAndTime = new Intl.DateTimeFormat('en', { ...date, ...clock, timeZoneName: 'short' });

/**
 * How something has developed. Where nothing was measured, the line has a gap. Times are in UTC,
 * as everywhere, so that they can be compared with others.
 */
export function TimeSeriesChart({
  title,
  timestamps,
  series,
  formatValue,
  kind,
  isStepped = false,
}: TimeSeriesChartProps) {
  const { palette } = useTheme().vars;
  const colours = [palette.chart.first, palette.chart.second];
  const isEmpty = series.every(({ values }) => values.every((value) => value === null));
  const isLong = (timestamps.at(-1) ?? 0) - (timestamps[0] ?? 0) > secondsPerDay;
  return (
    <Box component="figure" aria-label={title} sx={{ m: 0 }}>
      <Typography component="figcaption" variant="subtitle1">
        {title}
      </Typography>
      <LineChart
        height={height}
        margin={{ bottom: 0 }}
        skipAnimation
        xAxis={[
          {
            data: timestamps.map((seconds) => new Date(seconds * 1000)),
            scaleType: 'utc',
            height: 28,
            valueFormatter: (at: Date, { location }) =>
              (location !== 'tick' ? dayAndTime : isLong ? day : time).format(at),
            // Or there would be several lines with the name of the same day.
            ...(isLong && { tickMinStep: secondsPerDay * 1000 }),
          },
        ]}
        yAxis={[{ min: 0, width: 72, valueFormatter: formatValue, ...axisOf(kind, series) }]}
        series={(isEmpty ? [] : series).map(({ label, values, isLimit = false }, index) => {
          const color = isLimit ? palette.text.secondary : colours[index];
          return {
            id: isLimit ? 'limit' : `line-${index}`,
            label,
            data: [...values],
            ...(color !== undefined && { color }),
            // A line needs two points. One on its own would not be seen.
            showMark: ({ index: at }) =>
              (values[at - 1] ?? null) === null && (values[at + 1] ?? null) === null,
            shape: 'circle',
            connectNulls: false,
            curve: isStepped ? 'stepAfter' : 'linear',
            valueFormatter: (value) => (value === null ? 'not measured' : formatValue(value)),
          };
        })}
        grid={{ horizontal: true }}
        hideLegend={series.length === 1}
        localeText={{ noData: 'Nothing was measured in this time' }}
        sx={{ '& path[data-series="limit"]': { strokeDasharray: '6 4' } }}
      />
    </Box>
  );
}

/** Returns how the axis for some values differs from any other. */
function axisOf(kind: TimeSeriesChartProps['kind'], series: readonly ChartSeries[]) {
  switch (kind) {
    case 'bytes': {
      const largest = Math.max(0, ...series.flatMap(({ values }) => values.map(Number)));
      const ticks = binaryTicks(largest);
      return { tickInterval: ticks, max: ticks.at(-1) ?? 1 };
    }
    case 'count':
      return { tickMinStep: 1 };
    case 'fraction':
      return { max: 1 };
    case undefined:
      return {};
  }
}
