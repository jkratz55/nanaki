import { act, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { renderWithProviders } from '@/test/renderWithProviders';
import { useNotify } from './useNotify';

function Example() {
  const notify = useNotify();
  return (
    <button
      onClick={() => {
        notify.success('First');
        notify.error('Second');
        notify.failure(new Error('secret detail'));
      }}
    >
      Go
    </button>
  );
}

describe('Notifier', () => {
  it('shows one message after the other, where screen readers notice them', async () => {
    const { container, user } = renderWithProviders(<Example />);
    const region = container.querySelector('[aria-live="polite"]');
    await user.click(screen.getByRole('button', { name: 'Go' }));
    expect(region).toContainElement(screen.getByText('First'));
    expect(screen.queryByText('Second')).toBeNull();
    await user.click(screen.getByRole('button', { name: 'Close' }));
    expect(screen.getByText('Second')).toBeVisible();
    await user.click(screen.getByRole('button', { name: 'Close' }));
    expect(screen.getByText(/Something unexpected went wrong/)).toBeVisible();
    expect(screen.queryByText(/secret detail/)).toBeNull();
  });

  it('removes a message after a while', async () => {
    renderWithProviders(<Example />);
    vi.useFakeTimers();
    act(() => {
      screen.getByRole('button', { name: 'Go' }).click();
    });
    expect(screen.getByText('First')).toBeVisible();
    await act(() => vi.advanceTimersByTimeAsync(6_500));
    expect(screen.queryByText('First')).toBeNull();
    expect(screen.getByText('Second')).toBeVisible();
  });
});
