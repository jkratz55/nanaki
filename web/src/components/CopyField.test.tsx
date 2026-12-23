import { act, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { renderWithProviders } from '@/test/renderWithProviders';
import { CopyField } from './CopyField';

describe('CopyField', () => {
  it('copies the value and says so', async () => {
    const { user } = renderWithProviders(<CopyField label="Host" value="orders.redis.svc" />);
    expect(screen.getByLabelText('Host')).toHaveAttribute('readonly');
    await user.click(screen.getByRole('button', { name: 'Copy host' }));
    expect(await navigator.clipboard.readText()).toBe('orders.redis.svc');
    expect(screen.getByRole('button', { name: 'Copied' })).toBeVisible();
    expect(
      await screen.findByRole('button', { name: 'Copy host' }, { timeout: 3_000 }),
    ).toBeVisible();
  });

  it('says what to do if the browser does not allow it', async () => {
    const { user } = renderWithProviders(<CopyField label="Host" value="orders.redis.svc" />);
    vi.spyOn(navigator.clipboard, 'writeText').mockRejectedValue(new Error('denied'));
    await user.click(screen.getByRole('button', { name: 'Copy host' }));
    await act(() => Promise.resolve());
    expect(screen.getByText(/did not allow copying/)).toBeVisible();
    expect(screen.queryByRole('button', { name: 'Copied' })).toBeNull();
  });
});
