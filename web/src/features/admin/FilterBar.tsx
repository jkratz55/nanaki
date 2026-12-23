import type { ReactNode } from 'react';
import Stack from '@mui/material/Stack';

interface FilterBarProps {
  children: ReactNode;
}

/** The filters above a table. */
export function FilterBar({ children }: FilterBarProps) {
  return (
    <Stack
      component="search"
      direction="row"
      sx={{ flexWrap: 'wrap', alignItems: 'center', gap: 2, mb: 2 }}
    >
      {children}
    </Stack>
  );
}
