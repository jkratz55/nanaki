import { readFileSync } from 'node:fs';
import { beforeEach, describe, expect, it, vi } from 'vitest';

const page = readFileSync('index.html', 'utf8');
const script = readFileSync('public/init-color-scheme.js', 'utf8');

describe('index.html', () => {
  const parsed = new DOMParser().parseFromString(page, 'text/html');

  it('has no inline scripts, which the Content-Security-Policy forbids', () => {
    for (const element of parsed.querySelectorAll('script')) {
      expect(element.getAttribute('src')).toMatch(/^\//);
      expect(element.textContent).toBe('');
    }
    for (const element of parsed.querySelectorAll('*')) {
      expect(element.getAttributeNames().filter((name) => name.startsWith('on'))).toEqual([]);
    }
  });

  it('sets the colour scheme before anything is drawn', () => {
    const first = parsed.querySelector('head > script');
    expect(first?.getAttributeNames()).toEqual(['src']); // Neither async nor deferred.
    expect(first?.getAttribute('src')).toBe('/init-color-scheme.js');
  });
});

describe('init-color-scheme.js', () => {
  const run = (prefersDark: boolean) => {
    vi.stubGlobal('matchMedia', () => ({ matches: prefersDark }));
    // eslint-disable-next-line @typescript-eslint/no-implied-eval, @typescript-eslint/no-unsafe-call -- It is a plain script, as in a browser.
    new Function(script)();
    return document.documentElement.className;
  };

  beforeEach(() => {
    document.documentElement.className = '';
  });

  it.each([
    [null, false, 'light'],
    [null, true, 'dark'],
    ['system', true, 'dark'],
    ['light', true, 'light'],
    ['dark', false, 'dark'],
    ['nonsense', false, 'light'],
  ])('with the setting %s and a device in dark mode: %s, chooses %s', (mode, isDark, expected) => {
    if (mode !== null) {
      localStorage.setItem('mui-mode', mode);
    }
    expect(run(isDark)).toBe(expected);
  });

  it('works if the browser blocks the storage', () => {
    vi.stubGlobal('localStorage', {
      getItem: () => {
        throw new Error('denied');
      },
      clear: vi.fn(),
    });
    expect(run(true)).toBe('dark');
  });
});
