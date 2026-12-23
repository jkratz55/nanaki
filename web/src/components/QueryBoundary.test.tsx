import { useQuery } from '@tanstack/react-query';
import { screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { ApiError } from '@/api/ApiError';
import { renderWithProviders } from '@/test/renderWithProviders';
import { QueryBoundary } from './QueryBoundary';

function failure(status: number) {
  return new ApiError({ status, code: 'internal', message: `Failed with ${status}` });
}

function Example({ load }: { load: () => Promise<string> }) {
  const query = useQuery({ queryKey: ['example'], queryFn: load });
  return (
    <>
      <button onClick={() => void query.refetch()}>Refresh</button>
      <QueryBoundary query={query} skeleton={<p>Loading</p>}>
        {(data) => <p>{data}</p>}
      </QueryBoundary>
    </>
  );
}

describe('QueryBoundary', () => {
  it('shows the skeleton and then the content', async () => {
    renderWithProviders(<Example load={() => Promise.resolve('content')} />);
    expect(screen.getByText('Loading')).toBeVisible();
    expect(await screen.findByText('content')).toBeVisible();
    expect(screen.queryByText('Loading')).toBeNull();
  });

  it('tries a second time by itself if that may help, and then leaves it to the user', async () => {
    const load = vi.fn(() => Promise.reject<string>(failure(500)));
    const { user } = renderWithProviders(<Example load={load} />);
    expect(await screen.findByRole('alert')).toHaveTextContent('Failed with 500');
    expect(load).toHaveBeenCalledTimes(2);
    load.mockResolvedValue('content');
    await user.click(screen.getByRole('button', { name: 'Try again' }));
    expect(await screen.findByText('content')).toBeVisible();
  });

  it('does not repeat what will fail again', async () => {
    const load = vi.fn(() => Promise.reject<string>(failure(404)));
    renderWithProviders(<Example load={load} />);
    await screen.findByRole('alert');
    expect(load).toHaveBeenCalledOnce();
  });

  it.each([
    [500, true],
    [404, false],
    [403, false],
  ])('after a refresh that failed with %i, still shows the content: %s', async (status, stays) => {
    const load = vi.fn(() => Promise.resolve('content'));
    const { user } = renderWithProviders(<Example load={load} />);
    await screen.findByText('content');
    load.mockRejectedValue(failure(status));
    await user.click(screen.getByRole('button', { name: 'Refresh' }));
    if (stays) {
      await vi.waitFor(() => {
        expect(load).toHaveBeenCalledTimes(3);
      });
      expect(screen.getByText('content')).toBeVisible();
    } else {
      expect(await screen.findByRole('alert')).toBeVisible();
      expect(screen.queryByText('content')).toBeNull();
    }
  });
});
