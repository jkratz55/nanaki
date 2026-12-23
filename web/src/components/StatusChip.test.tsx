import { screen } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import { renderWithProviders } from '@/test/renderWithProviders';
import { StatusChip } from './StatusChip';
import { statuses, type Status } from './statuses';

const all = Object.entries(statuses) as [Status, (typeof statuses)[Status]][];

describe('StatusChip', () => {
  it.each<[Status, string, string]>([
    ['ready', 'Success', 'CheckCircleIcon'],
    ['degraded', 'Warning', 'WarningIcon'],
    ['missing', 'Warning', 'WarningIcon'],
    ['failed', 'Error', 'ErrorIcon'],
    ['rejected', 'Error', 'ErrorIcon'],
    ['deleted', 'Default', 'BlockIcon'],
    ['awaiting_approval', 'Warning', 'WarningIcon'],
    ['succeeded', 'Success', 'CheckCircleIcon'],
    ['timed_out', 'Error', 'ErrorIcon'],
    ['disconnected', 'Error', 'ErrorIcon'],
    ['denied', 'Warning', 'WarningIcon'],
    ['revoked', 'Default', 'BlockIcon'],
  ])('shows %s in the colour %s with the icon %s', (status, colour, icon) => {
    const { container } = renderWithProviders(<StatusChip status={status} />);
    expect(container.querySelector('.MuiChip-root')?.className).toContain(`color${colour}`);
    expect(screen.getByTestId(icon)).toBeVisible();
  });

  it.each<[Status]>([['requested'], ['provisioning'], ['updating'], ['deleting'], ['running']])(
    'shows that %s is still going on',
    (status) => {
      const { container } = renderWithProviders(<StatusChip status={status} />);
      expect(container.querySelector('.MuiChip-root')?.className).toContain('colorInfo');
      expect(container.querySelector('.MuiCircularProgress-root')).toBeVisible();
    },
  );

  it.each(all)('never says %s by colour alone', (status, { label }) => {
    const { container } = renderWithProviders(<StatusChip status={status} />);
    expect(screen.getByText(label)).toBeVisible();
    expect(container.querySelector('.MuiChip-icon')).toBeVisible();
  });
});
