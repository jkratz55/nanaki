import { screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { renderWithProviders } from '@/test/renderWithProviders';
import { reloadPage } from '../session/reloadPage';
import { ErrorBoundary } from './ErrorBoundary';

function Broken(): never {
  throw new Error('secret detail');
}

describe('ErrorBoundary', () => {
  it('shows a message instead of an empty page', async () => {
    vi.spyOn(console, 'error').mockImplementation(() => undefined);
    const { user } = renderWithProviders(
      <ErrorBoundary>
        <Broken />
      </ErrorBoundary>,
    );
    expect(screen.getByRole('alert')).toHaveTextContent('Something unexpected went wrong');
    expect(screen.queryByText(/secret detail/)).toBeNull();
    await user.click(screen.getByRole('button', { name: 'Try again' }));
    expect(reloadPage).toHaveBeenCalledOnce();
  });
});
