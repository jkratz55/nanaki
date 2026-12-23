import { screen, waitFor } from '@testing-library/react';
import { expect, it, vi } from 'vitest';
import { ApiError } from '@/api/ApiError';
import { renderWithProviders } from '@/test/renderWithProviders';
import { ConfirmRequestDialog } from './ConfirmRequestDialog';

const texts = { title: 'Delete it?', action: 'Delete', children: 'It will be gone.' };

it('sends the request once the user has agreed', async () => {
  const [send, onDone, onClose] = [vi.fn(() => Promise.resolve()), vi.fn(), vi.fn()];
  const { user } = renderWithProviders(
    <ConfirmRequestDialog {...texts} isOpen send={send} onDone={onDone} onClose={onClose} />,
  );
  expect(send).not.toHaveBeenCalled();
  await user.click(await screen.findByRole('button', { name: 'Delete' }));
  await waitFor(() => {
    expect(onClose).toHaveBeenCalledOnce();
  });
  expect(send).toHaveBeenCalledOnce();
  expect(onDone).toHaveBeenCalledOnce();
});

it('stays open to say why the request has failed', async () => {
  const send = () =>
    Promise.reject(new ApiError({ status: 409, code: 'invalid_state', message: 'Not now.' }));
  const [onDone, onClose] = [vi.fn(), vi.fn()];
  const { user } = renderWithProviders(
    <ConfirmRequestDialog {...texts} isOpen send={send} onDone={onDone} onClose={onClose} />,
  );
  await user.click(await screen.findByRole('button', { name: 'Delete' }));
  expect(await screen.findByRole('alert')).toHaveTextContent('Not now.');
  expect(onDone).not.toHaveBeenCalled();
  expect(onClose).not.toHaveBeenCalled();
  await user.click(screen.getByRole('button', { name: 'Back' }));
  expect(onClose).toHaveBeenCalledOnce();
  expect(screen.queryByRole('alert')).toBeNull();
});

it('asks for the name if the consequences are serious', async () => {
  const send = vi.fn(() => Promise.resolve());
  const { user } = renderWithProviders(
    <ConfirmRequestDialog
      {...texts}
      typedName="aks-test"
      isOpen
      send={send}
      onDone={vi.fn()}
      onClose={vi.fn()}
    />,
  );
  expect(await screen.findByRole('button', { name: 'Delete' })).toBeDisabled();
  await user.type(screen.getByRole('textbox', { name: 'Type aks-test to confirm' }), 'aks-test');
  await user.click(screen.getByRole('button', { name: 'Delete' }));
  expect(send).toHaveBeenCalledOnce();
});
