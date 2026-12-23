import type { ReactNode } from 'react';
import Box from '@mui/material/Box';
import Breadcrumbs from '@mui/material/Breadcrumbs';
import Link from '@mui/material/Link';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import { Link as RouterLink } from 'react-router';

interface PageHeaderProps {
  /** Also becomes the title of the browser tab. */
  title: string;
  /** The pages above this one, the topmost first. */
  breadcrumbs?: { label: string; to: string }[];
  /** Shown next to the title, such as a status. */
  children?: ReactNode;
  /** Buttons on the right. */
  actions?: ReactNode;
}

/** The title of a page, with the way back and what can be done here. */
export function PageHeader({ title, breadcrumbs = [], children, actions }: PageHeaderProps) {
  return (
    <Box component="header" sx={{ mb: 3 }}>
      <title>{`${title} · Nanaki`}</title>
      {breadcrumbs.length > 0 && (
        <Breadcrumbs sx={{ mb: 1, typography: 'body2' }}>
          {breadcrumbs.map(({ label, to }) => (
            <Link key={to} component={RouterLink} to={to} color="inherit" underline="hover">
              {label}
            </Link>
          ))}
        </Breadcrumbs>
      )}
      <Stack
        direction="row"
        sx={{ alignItems: 'center', justifyContent: 'space-between', flexWrap: 'wrap', gap: 2 }}
      >
        <Stack
          direction="row"
          sx={{ alignItems: 'center', flexWrap: 'wrap', gap: 1.5, minWidth: 0 }}
        >
          <Typography component="h1" variant="h5" sx={{ overflowWrap: 'anywhere' }}>
            {title}
          </Typography>
          {children}
        </Stack>
        {actions !== undefined && (
          <Stack direction="row" sx={{ alignItems: 'center', flexWrap: 'wrap', gap: 1 }}>
            {actions}
          </Stack>
        )}
      </Stack>
    </Box>
  );
}
