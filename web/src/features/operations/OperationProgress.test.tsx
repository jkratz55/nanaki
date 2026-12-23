import { act, screen, within } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { Operation } from '@/api/generated';
import { finishedRestart, restart } from '@/test/fixtures/operation';
import { renderWithProviders } from '@/test/renderWithProviders';
import { OperationProgress } from './OperationProgress';

const show = (operation: Operation) =>
  renderWithProviders(<OperationProgress operation={operation} />);

describe('OperationProgress', () => {
  afterEach(() => {
    vi.useRealTimers();
  });

  it('counts the seconds as long as it goes on', () => {
    vi.useFakeTimers({ now: Date.parse('2026-07-30T14:05:58Z') });
    show({ ...restart, status: 'running' });
    expect(screen.getByRole('status')).toHaveTextContent('Running58 s');
    expect(screen.getByRole('progressbar', { name: 'In progress' })).toBeVisible();
    act(() => {
      vi.advanceTimersByTime(4_000);
    });
    expect(screen.getByRole('status')).toHaveTextContent('Running1 min 2 s');
    expect(screen.queryByRole('alert')).toBeNull();
  });

  it('shows what was reported on the way, how long it took and what came of it', () => {
    const setInterval = vi.spyOn(window, 'setInterval');
    show(finishedRestart);
    expect(setInterval).not.toHaveBeenCalled(); // Nothing is counted any more.
    expect(screen.getByRole('status')).toHaveTextContent('Succeeded2 min 23 s');
    expect(screen.queryByRole('progressbar', { name: 'In progress' })).toBeNull();
    const progress = within(screen.getByRole('list', { name: 'Progress' }));
    expect(progress.getByRole('listitem')).toHaveTextContent('1 min 10 s1/3 pods restarted');
    expect(screen.getByRole('alert')).toHaveTextContent('3 pods replaced in 2 min 22 s.');
  });

  it('says why it has failed', () => {
    show({
      ...finishedRestart,
      status: 'failed',
      result: null,
      errorCode: 'no_master',
      errorMessage: 'No pod is the master',
    });
    const alert = screen.getByRole('alert');
    expect(alert).toHaveTextContent('It has failedNo pod is the masterCode: no_master');
  });

  it('says that the time was not enough', () => {
    show({ ...finishedRestart, status: 'timed_out', result: null });
    const alert = screen.getByRole('alert');
    expect(alert).toHaveTextContent('It took too longNothing more is known.');
    expect(alert).not.toHaveTextContent('Code');
  });
});
