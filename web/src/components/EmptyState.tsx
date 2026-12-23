import type { ReactNode } from 'react';
import Box from '@mui/material/Box';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';

interface EmptyStateProps {
  /** An icon of MUI. */
  icon: ReactNode;
  title: string;
  description?: string;
  /** Usually a button. */
  action?: ReactNode;
}

/** Shown where there is nothing to show, with what to do about it. */
export function EmptyState({ icon, title, description, action }: EmptyStateProps) {
  return (
    <Stack sx={{ alignItems: 'center', textAlign: 'center', gap: 1, px: 2, py: 8 }}>
      <Box aria-hidden sx={{ color: 'text.secondary', '& svg': { fontSize: 48 } }}>
        {icon}
      </Box>
      <Typography component="h2" variant="subtitle1">
        {title}
      </Typography>
      {description !== undefined && (
        <Typography variant="body2" color="textSecondary" sx={{ maxWidth: '60ch' }}>
          {description}
        </Typography>
      )}
      {action !== undefined && <Box sx={{ mt: 1 }}>{action}</Box>}
    </Stack>
  );
}
