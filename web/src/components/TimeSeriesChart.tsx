import Box from '@mui/material/Box';
import Typography from '@mui/material/Typography';
import { LineChart } from '@mui/x-charts/LineChart';

interface TimeSeriesChartProps {
  title: string;
  /** Unix seconds, as the API returns them. */
  timestamps: readonly number[];
  /** A value for each time; null where nothing was measured. */
  series: readonly { label: string; values: readonly (number | null)[] }[];
  /** Writes a value for the axis and the tooltip, with its unit. */
  formatValue: (value: number) => string;
}

const height = 240;
const minutesAndHours = new Intl.DateTimeFormat('en', {
  hour: '2-digit',
  minute: '2-digit',
  hourCycle: 'h23',
});
const withDay = new Intl.DateTimeFormat('en', {
  month: 'short',
  day: 'numeric',
  hour: '2-digit',
  minute: '2-digit',
  hourCycle: 'h23',
});

/** How something has developed. Where nothing was measured, the line has a gap. */
export function TimeSeriesChart({ title, timestamps, series, formatValue }: TimeSeriesChartProps) {
  const isEmpty = series.every(({ values }) => values.every((value) => value === null));
  return (
    <Box component="figure" aria-label={title} sx={{ m: 0 }}>
      <Typography component="figcaption" variant="subtitle1">
        {title}
      </Typography>
      <LineChart
        height={height}
        skipAnimation
        xAxis={[
          {
            data: timestamps.map((seconds) => new Date(seconds * 1000)),
            scaleType: 'time',
            valueFormatter: (at: Date, { location }) =>
              (location === 'tick' ? minutesAndHours : withDay).format(at),
          },
        ]}
        yAxis={[{ min: 0, width: 72, valueFormatter: formatValue }]}
        series={(isEmpty ? [] : series).map(({ label, values }) => ({
          label,
          data: [...values],
          showMark: false,
          connectNulls: false,
          curve: 'linear',
          valueFormatter: (value) => (value === null ? 'not measured' : formatValue(value)),
        }))}
        grid={{ horizontal: true }}
        hideLegend={series.length === 1}
        localeText={{ noData: 'Nothing was measured in this time' }}
      />
    </Box>
  );
}
