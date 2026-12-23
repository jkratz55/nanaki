import { act, fireEvent, screen } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { ApiError } from '@/api/ApiError';
import { renderWithProviders } from '@/test/renderWithProviders';
import { SecretField } from './SecretField';

const secret = 'correct horse';

describe('SecretField', () => {
  beforeEach(() => {
    vi.useFakeTimers();
  });

  const wait = (ms: number) => act(() => vi.advanceTimersByTimeAsync(ms));
  const show = (reveal: () => Promise<string>) =>
    renderWithProviders(<SecretField label="Password" reveal={reveal} />);
  const press = async (name: string) => {
    fireEvent.click(screen.getByRole('button', { name }));
    await wait(0);
  };

  it('fetches the secret only when the user asks for it', async () => {
    const reveal = vi.fn(() => Promise.resolve(secret));
    show(reveal);
    expect(reveal).not.toHaveBeenCalled();
    expect(screen.queryByRole('button', { name: 'Copy password' })).toBeNull();
    await press('Show password');
    expect(screen.getByLabelText('Password')).toHaveValue(secret);
    expect(screen.getByRole('button', { name: 'Copy password' })).toBeVisible();
    expect(reveal).toHaveBeenCalledOnce();
  });

  it('forgets the secret after 30 seconds, and fetches it again', async () => {
    const reveal = vi.fn(() => Promise.resolve(secret));
    const { container } = show(reveal);
    await press('Show password');
    await wait(29_000);
    expect(screen.getByLabelText('Password')).toHaveValue(secret);
    await wait(1_000);
    expect(screen.getByLabelText('Password')).not.toHaveValue(secret);
    expect(container.innerHTML).not.toContain(secret);
    await press('Show password');
    expect(reveal).toHaveBeenCalledTimes(2);
    await wait(29_000);
    expect(screen.getByLabelText('Password')).toHaveValue(secret);
  });

  it('can be hidden at once', async () => {
    show(() => Promise.resolve(secret));
    await press('Show password');
    await press('Hide password');
    expect(screen.getByLabelText('Password')).not.toHaveValue(secret);
  });

  it('leaves the secret in no cache', async () => {
    const { queryClient } = show(() => Promise.resolve(secret));
    await press('Show password');
    const cached = [
      ...queryClient.getMutationCache().getAll(),
      ...queryClient.getQueryCache().getAll(),
    ].map(({ state }) => state);
    expect(cached).toHaveLength(1);
    expect(JSON.stringify(cached)).not.toContain(secret);
  });

  it('says why the secret cannot be shown', async () => {
    const error = new ApiError({
      status: 409,
      code: 'cluster_offline',
      message: 'Cluster offline',
    });
    show(() => Promise.reject(error));
    await press('Show password');
    expect(screen.getByText('Cluster offline')).toBeVisible();
    expect(screen.getByRole('button', { name: 'Show password' })).toBeEnabled();
  });
});
