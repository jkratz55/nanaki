import { MutationObserver, onlineManager } from '@tanstack/react-query';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { createQueryClient } from './queryClient';

afterEach(() => {
  onlineManager.setOnline(true);
});

describe('createQueryClient', () => {
  // Otherwise a flush that was confirmed without a connection would happen some time later.
  it('does not put off what is confirmed while the browser is offline', async () => {
    const send = vi.fn(() => Promise.reject(new Error('Nanaki cannot be reached')));
    onlineManager.setOnline(false);
    const observer = new MutationObserver(createQueryClient(), { mutationFn: send });
    await expect(observer.mutate()).rejects.toThrow('Nanaki cannot be reached');
    onlineManager.setOnline(true);
    expect(send).toHaveBeenCalledTimes(1);
  });

  it('says at once that nothing can be loaded', async () => {
    const load = vi.fn(() => Promise.reject(new Error('Nanaki cannot be reached')));
    onlineManager.setOnline(false);
    const loading = createQueryClient().query({ queryKey: ['x'], queryFn: load });
    await expect(loading).rejects.toThrow('Nanaki cannot be reached');
  });
});
