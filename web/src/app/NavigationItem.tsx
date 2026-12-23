import type { ReactNode } from 'react';
import Box from '@mui/material/Box';
import Chip from '@mui/material/Chip';
import ListItem from '@mui/material/ListItem';
import ListItemButton from '@mui/material/ListItemButton';
import ListItemIcon from '@mui/material/ListItemIcon';
import ListItemText from '@mui/material/ListItemText';
import { visuallyHidden } from '@mui/utils';
import { NavLink } from 'react-router';

interface NavigationItemProps {
  to: string;
  label: string;
  icon: ReactNode;
  /** A number to draw attention to, and what it counts. Zero is not shown. */
  badge?: { count: number; meaning: string };
}

/** A link in the navigation. It is marked while its page, or a page below that, is shown. */
export function NavigationItem({ to, label, icon, badge }: NavigationItemProps) {
  return (
    <ListItem disablePadding>
      <ListItemButton
        component={NavLink}
        to={to}
        sx={{
          mx: 1,
          borderRadius: 1,
          '&.active': { bgcolor: 'action.selected', color: 'primary.main' },
          '&.active .MuiListItemIcon-root': { color: 'inherit' },
        }}
      >
        <ListItemIcon sx={{ minWidth: 40 }}>{icon}</ListItemIcon>
        <ListItemText primary={label} slotProps={{ primary: { variant: 'body2' } }} />
        {badge !== undefined && badge.count > 0 && (
          <Chip
            color="primary"
            label={
              <>
                {badge.count}
                <Box component="span" sx={visuallyHidden}>
                  {` ${badge.meaning}`}
                </Box>
              </>
            }
          />
        )}
      </ListItemButton>
    </ListItem>
  );
}
