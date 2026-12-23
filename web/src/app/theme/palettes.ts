import type { PaletteOptions } from '@mui/material/styles';

// Text needs a contrast of 4.5 (WCAG 2.1 AA). MUI chooses white or black text on a colour by it.
const contrastThreshold = 4.5;

/** The colours on a light background. palettes.test.ts checks that they are readable. */
export const lightPalette = {
  contrastThreshold,
  primary: { main: '#3D5AFE' },
  secondary: { main: '#00897B' },
  success: { main: '#256B2A' },
  info: { main: '#01579B' },
  warning: { main: '#8F4700' },
  error: { main: '#B71C1C' },
  background: { default: '#F6F7F9', paper: '#FFFFFF' },
  text: { primary: '#14171F', secondary: '#565D6B' },
  divider: 'rgba(15, 17, 21, 0.10)',
} satisfies PaletteOptions;

/** The colours on a dark background. */
export const darkPalette = {
  contrastThreshold,
  primary: { main: '#8C9EFF' },
  secondary: { main: '#4DB6AC' },
  success: { main: '#81C784' },
  info: { main: '#64B5F6' },
  warning: { main: '#FFB74D' },
  error: { main: '#EF9A9A' },
  background: { default: '#0F1115', paper: '#171A21' },
  text: { primary: '#ECEEF2', secondary: '#A4ABB8' },
  divider: 'rgba(255, 255, 255, 0.10)',
} satisfies PaletteOptions;
