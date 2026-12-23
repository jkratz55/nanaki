import { screen } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { giveChartsASize } from '@/test/chartSize';
import { renderWithProviders } from '@/test/renderWithProviders';
import { TimeSeriesChart } from './TimeSeriesChart';

const timestamps = [0, 60, 120, 180, 240].map((seconds) => 1_785_400_000 + seconds);

function show(...values: (number | null)[][]) {
  return renderWithProviders(
    <TimeSeriesChart
      title="Memory"
      timestamps={timestamps}
      series={values.map((each, index) => ({ label: `Series ${index}`, values: each }))}
      formatValue={(value) => `${value} MiB`}
    />,
  );
}

describe('TimeSeriesChart', () => {
  beforeEach(giveChartsASize);
  afterEach(() => {
    vi.unstubAllEnvs();
  });

  it('leaves a gap where nothing was measured', () => {
    const { container } = show([1, 2, null, 4, 5]);
    const line = container.querySelector('.MuiLineElement-root, .MuiLineChart-line');
    expect(line?.getAttribute('d')?.match(/M/g)).toHaveLength(2);
    expect(screen.getByRole('figure', { name: 'Memory' })).toBeVisible();
  });

  it('says so if nothing was measured at all', () => {
    show([null, null, null, null, null], [null, null, null, null, null]);
    expect(screen.getByText('Nothing was measured in this time')).toBeInTheDocument();
  });

  it('explains the lines if there are several', () => {
    show([1, 2, 3, 4, 5], [2, 3, 4, 5, 6]);
    expect(screen.getByText('Series 1')).toBeVisible();
  });

  it('marks a measurement that has no neighbours, which no line would show', () => {
    const marks = '.MuiMarkElement-root, .MuiLineChart-mark';
    expect(show([1, null, 3, 4, null]).container.querySelectorAll(marks)).toHaveLength(1);
  });

  it('tells a limit from what is measured', () => {
    const { container } = renderWithProviders(
      <TimeSeriesChart
        title="Memory"
        timestamps={timestamps}
        series={[
          { label: 'Used', values: [1, 2, 3, 4, 5] },
          { label: 'Limit', values: [9, 9, 9, 9, 9], isLimit: true },
        ]}
        formatValue={String}
      />,
    );
    const line = (id: string) => container.querySelector(`path[data-series="${id}"]`);
    expect(line('line-0')).toHaveAttribute('stroke', 'var(--mui-palette-chart-first)');
    expect(line('limit')).toHaveAttribute('stroke', 'var(--mui-palette-text-secondary)');
    expect(line('limit')).toHaveStyle({ strokeDasharray: '6 4' });
  });

  it('has round times in UTC, wherever the user is', () => {
    vi.stubEnv('TZ', 'Asia/Kolkata'); // Half an hour off.
    renderWithProviders(
      <TimeSeriesChart
        title="Memory"
        timestamps={timestamps.map((_, index) => 1_785_369_600 + index * 6 * 3_600)}
        series={[{ label: 'Used', values: [1, 2, 3, 4, 5] }]}
        formatValue={String}
      />,
    );
    const times = screen.getAllByText(/^\d\d:\d\d$/).map(({ textContent }) => textContent);
    expect(times).toContain('12:00');
    expect(times.every((time) => time.endsWith(':00'))).toBe(true);
  });

  it('writes every day once if the time is long', () => {
    renderWithProviders(
      <TimeSeriesChart
        title="Memory"
        timestamps={timestamps.map((_, index) => 1_785_400_000 + index * 86_400)}
        series={[{ label: 'Used', values: [1, 2, 3, 4, 5] }]}
        formatValue={String}
      />,
    );
    const days = screen.getAllByText(/^(Jul|Aug) \d+$/).map(({ textContent }) => textContent);
    expect(days).toEqual(['Jul 31', 'Aug 1', 'Aug 2', 'Aug 3']);
  });

  it.each([
    ['bytes', [100, 900, null, 300, 5], ['0', '256', '512', '768', '1024']],
    ['count', [1, 0, null, 1, 1], ['0', '1']],
    ['fraction', [0.1, 0.1, null, 0.1, 0.1], ['0', '0.5', '1']],
  ] as const)('has an axis for %s', (kind, values, expected) => {
    const { container } = renderWithProviders(
      <TimeSeriesChart
        title="Something"
        timestamps={timestamps}
        series={[{ label: 'Used', values }]}
        formatValue={String}
        kind={kind}
      />,
    );
    const labels = [...container.querySelectorAll('.MuiChartsAxis-directionY text')];
    const texts = labels.map(({ textContent }) => textContent);
    expect(texts.filter((text) => text !== '')).toEqual(expected);
  });
});
