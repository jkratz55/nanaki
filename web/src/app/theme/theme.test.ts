import { describe, expect, it } from 'vitest';
import { darkPalette, lightPalette } from './palettes';
import { theme } from './theme';

/** Returns the relative luminance of a colour (WCAG 2.1). */
function luminance(hex: string): number {
  const [red = 0, green = 0, blue = 0] = [1, 3, 5].map((start) => {
    const value = parseInt(hex.slice(start, start + 2), 16) / 255;
    return value <= 0.04045 ? value / 12.92 : ((value + 0.055) / 1.055) ** 2.4;
  });
  return 0.2126 * red + 0.7152 * green + 0.0722 * blue;
}

function contrast(one: string, other: string): number {
  const [dark = 0, light = 0] = [luminance(one), luminance(other)].toSorted((a, b) => a - b);
  return (light + 0.05) / (dark + 0.05);
}

const schemes = [
  { name: 'light', palette: lightPalette },
  { name: 'dark', palette: darkPalette },
];

describe('theme', () => {
  it.each(schemes)('has readable text in the $name colour scheme', ({ palette }) => {
    const texts = {
      'text.primary': palette.text.primary,
      'text.secondary': palette.text.secondary,
      primary: palette.primary.main,
      success: palette.success.main,
      info: palette.info.main,
      warning: palette.warning.main,
      error: palette.error.main,
    };
    for (const [name, colour] of Object.entries(texts)) {
      for (const background of Object.values(palette.background)) {
        expect(contrast(colour, background), `${name} on ${background}`).toBeGreaterThanOrEqual(
          4.5,
        );
      }
    }
  });

  // Lines need less contrast than text (WCAG 2.1, 1.4.11).
  it.each(schemes)('has visible lines in charts in the $name colour scheme', ({ palette }) => {
    for (const colour of Object.values(palette.chart)) {
      expect(contrast(colour, palette.background.paper)).toBeGreaterThanOrEqual(3);
    }
  });

  it('knows the contrast of black and white', () => {
    expect(contrast('#000000', '#FFFFFF')).toBeCloseTo(21);
  });

  it('chooses the colour scheme by the class that init-color-scheme.js sets', () => {
    expect(theme.getColorSchemeSelector('dark')).toBe('.dark &');
    expect(theme.getColorSchemeSelector('light')).toBe('.light &');
  });
});
