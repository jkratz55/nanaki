import { useState } from 'react';
import { screen, waitFor } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { renderWithProviders } from '@/test/renderWithProviders';
import { TypedConfirmDialog } from './TypedConfirmDialog';

interface ExampleProps {
  onConfirm: () => void;
  isPending?: boolean;
}

function Example({ onConfirm, isPending = false }: ExampleProps) {
  const [isOpen, setIsOpen] = useState(true);
  return (
    <>
      <button
        onClick={() => {
          setIsOpen(true);
        }}
      >
        Open
      </button>
      <TypedConfirmDialog
        isOpen={isOpen}
        title="Delete orders-cache?"
        action="Delete"
        name="orders-cache"
        isPending={isPending}
        onConfirm={onConfirm}
        onClose={() => {
          setIsOpen(false);
        }}
      >
        All data is lost.
      </TypedConfirmDialog>
    </>
  );
}

const field = () => screen.getByLabelText('Type orders-cache to confirm');

describe('TypedConfirmDialog', () => {
  it('goes on only if the name is typed exactly', async () => {
    const onConfirm = vi.fn();
    const { user } = renderWithProviders(<Example onConfirm={onConfirm} />);
    expect(
      screen.getByRole('dialog', { name: 'Delete orders-cache?' }),
    ).toHaveAccessibleDescription(/All data is lost/);
    expect(field()).toHaveFocus();
    for (const wrong of ['orders', 'Orders-cache', 'orders-cache ']) {
      await user.clear(field());
      await user.type(field(), `${wrong}{Enter}`);
      expect(screen.getByRole('button', { name: 'Delete' })).toBeDisabled();
    }
    expect(onConfirm).not.toHaveBeenCalled();
    await user.clear(field());
    await user.type(field(), 'orders-cache');
    await user.click(screen.getByRole('button', { name: 'Delete' }));
    expect(onConfirm).toHaveBeenCalledOnce();
    await user.type(field(), '{Enter}');
    expect(onConfirm).toHaveBeenCalledTimes(2);
  });

  it('forgets what was typed when it is closed', async () => {
    const { user } = renderWithProviders(<Example onConfirm={vi.fn()} />);
    await user.type(field(), 'orders-cache');
    await user.click(screen.getByRole('button', { name: 'Back' }));
    await waitFor(() => {
      expect(screen.queryByRole('dialog')).toBeNull();
    });
    await user.click(screen.getByRole('button', { name: 'Open' }));
    expect(field()).toHaveValue('');
    expect(screen.getByRole('button', { name: 'Delete' })).toBeDisabled();
  });

  it('stays open, and sends nothing twice, while it is being done', async () => {
    const onConfirm = vi.fn();
    const { user } = renderWithProviders(<Example onConfirm={onConfirm} isPending />);
    await user.type(field(), 'orders-cache{Enter}{Escape}');
    expect(onConfirm).not.toHaveBeenCalled();
    expect(screen.getByRole('dialog')).toBeVisible();
    expect(screen.getByRole('button', { name: 'Back' })).toBeDisabled();
  });
});
