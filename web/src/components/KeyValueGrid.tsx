import type { ReactNode } from 'react';
import Box from '@mui/material/Box';
import Typography from '@mui/material/Typography';

interface KeyValueGridProps {
  items: { label: string; value: ReactNode }[];
}

/** Properties and their values, side by side. */
export function KeyValueGrid({ items }: KeyValueGridProps) {
  return (
    <Box
      component="dl"
      sx={{
        display: 'grid',
        gridTemplateColumns: 'minmax(0, 1fr) minmax(0, 2fr)',
        columnGap: 2,
        rowGap: 1,
        m: 0,
      }}
    >
      {items.map(({ label, value }) => (
        // A group of <dl>, without a box of its own in the layout.
        <Box key={label} sx={{ display: 'contents' }}>
          <Typography component="dt" variant="body2" color="textSecondary">
            {label}
          </Typography>
          <Typography component="dd" variant="body2" sx={{ m: 0, overflowWrap: 'anywhere' }}>
            {value}
          </Typography>
        </Box>
      ))}
    </Box>
  );
}
