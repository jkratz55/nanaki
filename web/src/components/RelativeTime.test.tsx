import { act, screen } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { renderWithProviders } from '@/test/renderWithProviders';
import { RelativeTime } from './RelativeTime';

describe('RelativeTime', () => {
  beforeEach(() => {
    vi.useFakeTimers({ now: Date.parse('2026-07-30T12:00:00Z') });
  });

  it('moves on with the time, and has the exact time for the tooltip', async () => {
    renderWithProviders(<RelativeTime at="2026-07-30T11:57:00Z" />);
    const time = screen.getByText('3 minutes ago');
    expect(time).toHaveAttribute('datetime', '2026-07-30T11:57:00Z');
    expect(time).toHaveAccessibleName('2026-07-30 11:57:00 UTC');
    await act(() => vi.advanceTimersByTimeAsync(60_000));
    expect(time).toHaveTextContent('4 minutes ago');
  });

  it('uses one timer for all, and none if there is nothing to show', () => {
    const start = vi.spyOn(window, 'setInterval');
    const stop = vi.spyOn(window, 'clearInterval');
    const { unmount } = renderWithProviders(
      <>
        <RelativeTime at="2026-07-30T11:57:00Z" />
        <RelativeTime at="2026-07-30T11:58:00Z" />
      </>,
    );
    const calls = start.mock.calls.map(([, ms]) => ms);
    expect(calls.filter((ms) => ms === 30_000)).toHaveLength(1);
    const timer: unknown = start.mock.results[calls.indexOf(30_000)]?.value;
    expect(stop).not.toHaveBeenCalledWith(timer);
    unmount();
    expect(stop).toHaveBeenCalledWith(timer);
  });
});
