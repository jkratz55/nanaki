import { createTheme } from '@mui/material/styles';
import type {} from '@mui/material/themeCssVarsAugmentation';
import { darkPalette, lightPalette } from './palettes';

declare module '@mui/material/styles' {
  interface TypographyVariants {
    /** For hosts, ports, commands and code. */
    fontFamilyCode: string;
  }
  interface TypographyVariantsOptions {
    fontFamilyCode?: string;
  }
}

/** The design of the application, with a light and a dark colour scheme (SPEC §15.3). */
export const theme = createTheme({
  cssVariables: { colorSchemeSelector: 'class' },
  colorSchemes: { light: { palette: lightPalette }, dark: { palette: darkPalette } },
  shape: { borderRadius: 10 },
  typography: {
    fontFamily: '"Inter Variable", system-ui, sans-serif',
    fontFamilyCode: '"JetBrains Mono Variable", ui-monospace, monospace',
    h5: { fontWeight: 600 },
    subtitle1: { fontWeight: 600 },
  },
  components: {
    MuiAppBar: { defaultProps: { elevation: 0, color: 'inherit' } },
    MuiButton: {
      defaultProps: { disableElevation: true },
      styleOverrides: { root: { textTransform: 'none' } },
    },
    MuiCard: { defaultProps: { variant: 'outlined' } },
    MuiChip: { defaultProps: { size: 'small' } },
    MuiDialog: { defaultProps: { fullWidth: true, maxWidth: 'sm' } },
    MuiTextField: { defaultProps: { size: 'small', variant: 'outlined' } },
    MuiTooltip: { defaultProps: { arrow: true } },
  },
});
