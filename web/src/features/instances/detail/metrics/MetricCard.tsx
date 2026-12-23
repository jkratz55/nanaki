import Card from '@mui/material/Card';
import CardContent from '@mui/material/CardContent';
import type { InstanceMetrics } from '@/api/generated';
import { TimeSeriesChart } from '@/components/TimeSeriesChart';
import type { MetricChart } from './charts';

interface MetricCardProps {
  chart: MetricChart;
  metrics: InstanceMetrics;
}

/** One chart of the metrics of an instance. */
export function MetricCard({ chart, metrics }: MetricCardProps) {
  const { series, ...appearance } = chart;
  return (
    <Card sx={{ height: '100%' }}>
      <CardContent>
        <TimeSeriesChart
          {...appearance}
          timestamps={metrics.timestamps}
          series={series.map(({ name, ...line }) => ({ ...line, values: metrics.series[name] }))}
        />
      </CardContent>
    </Card>
  );
}
