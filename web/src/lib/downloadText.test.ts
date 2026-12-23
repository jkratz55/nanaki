import { expect, it, vi } from 'vitest';
import { downloadText } from './downloadText';

it('saves the text under the name', () => {
  let blob: Blob | undefined;
  // jsdom has no object URLs.
  URL.createObjectURL = vi.fn((content: Blob) => {
    blob = content;
    return 'blob:ca';
  });
  const revoke = vi.fn();
  URL.revokeObjectURL = revoke;
  const saved: string[] = [];
  const click = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(function (
    this: HTMLAnchorElement,
  ) {
    saved.push(`${this.download} from ${this.href}`);
  });
  downloadText('ca.crt', 'certificate');
  click.mockRestore();
  expect(saved).toEqual(['ca.crt from blob:ca']);
  expect(blob?.size).toBe('certificate'.length);
  expect(revoke).toHaveBeenCalledWith('blob:ca');
});
