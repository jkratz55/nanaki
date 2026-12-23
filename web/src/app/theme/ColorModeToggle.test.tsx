import { screen } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import { renderWithProviders } from '@/test/renderWithProviders';
import { ColorModeToggle } from './ColorModeToggle';

describe('ColorModeToggle', () => {
  it('goes from the colours of the device to light and dark, and back', async () => {
    const { user } = renderWithProviders(<ColorModeToggle />);
    const click = () => user.click(screen.getByRole('button'));
    expect(screen.getByRole('button')).toHaveAccessibleName(/^Colours: as on this device/);
    await click();
    expect(screen.getByRole('button')).toHaveAccessibleName(/^Colours: light/);
    await click();
    expect(screen.getByRole('button')).toHaveAccessibleName(/^Colours: dark/);
    expect(document.documentElement).toHaveClass('dark');
    // public/init-color-scheme.js reads this.
    expect(localStorage.getItem('mui-mode')).toBe('dark');
    await click();
    expect(localStorage.getItem('mui-mode')).toBe('system');
  });
});
