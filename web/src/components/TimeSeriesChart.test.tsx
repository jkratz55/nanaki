import { screen } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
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
  beforeEach(() => {
    // The library draws nothing without a size, and jsdom has no layout.
    vi.spyOn(HTMLElement.prototype, 'clientWidth', 'get').mockReturnValue(600);
    vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockReturnValue(
      new DOMRect(0, 0, 600, 240),
    );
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
});
