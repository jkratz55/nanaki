import { act, fireEvent, screen } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { renderWithProviders } from '@/test/renderWithProviders';
import { SearchField } from './SearchField';

describe('SearchField', () => {
  const onChange = vi.fn();

  beforeEach(() => {
    vi.useFakeTimers();
  });

  function type(text: string) {
    fireEvent.change(screen.getByRole('searchbox', { name: 'Search' }), {
      target: { value: text },
    });
  }

  function wait(ms: number) {
    act(() => {
      vi.advanceTimersByTime(ms);
    });
  }

  it('passes on what was typed once the user pauses', () => {
    renderWithProviders(<SearchField label="Search" value="" onChange={onChange} />);
    type('or');
    wait(299);
    type('orders');
    expect(screen.getByRole('searchbox')).toHaveValue('orders');
    wait(299);
    expect(onChange).not.toHaveBeenCalled();
    wait(1);
    expect(onChange.mock.calls).toEqual([['orders']]);
  });

  it('passes on nothing if the user returns to what was there', () => {
    renderWithProviders(<SearchField label="Search" value="orders" onChange={onChange} />);
    type('order');
    type('orders');
    wait(1_000);
    expect(onChange).not.toHaveBeenCalled();
  });

  it('passes on nothing after it has gone', () => {
    const { unmount } = renderWithProviders(
      <SearchField label="Search" value="" onChange={onChange} />,
    );
    type('orders');
    unmount();
    wait(1_000);
    expect(onChange).not.toHaveBeenCalled();
  });
});
