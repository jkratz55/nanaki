import { act, renderHook, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import type { PropsWithChildren } from 'react';
import { expect, it, vi } from 'vitest';
import { useSubmission } from './useSubmission';

const queryClient = new QueryClient();

function Wrapper({ children }: PropsWithChildren) {
  return <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>;
}

it('stays pending after its success, until the form is gone', async () => {
  const send = vi.fn(() => Promise.resolve('created'));
  const onSuccess = vi.fn();
  const { result } = renderHook(() => useSubmission({ name: 'orders' }, { send, onSuccess }), {
    wrapper: Wrapper,
  });
  expect(result.current.isPending).toBe(false);
  act(() => {
    result.current.submit();
  });
  await waitFor(() => {
    expect(onSuccess).toHaveBeenCalledOnce();
  });
  expect(result.current.isPending).toBe(true);
});

it('sends nothing as long as something is missing', () => {
  const send = vi.fn(() => Promise.resolve('created'));
  const { result } = renderHook(() => useSubmission(null, { send, onSuccess: vi.fn() }), {
    wrapper: Wrapper,
  });
  act(() => {
    result.current.submit();
  });
  expect(send).not.toHaveBeenCalled();
});
