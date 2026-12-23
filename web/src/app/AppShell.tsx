import { useState } from 'react';
import Add from '@mui/icons-material/Add';
import Menu from '@mui/icons-material/Menu';
import AppBar from '@mui/material/AppBar';
import Box from '@mui/material/Box';
import Button from '@mui/material/Button';
import Drawer from '@mui/material/Drawer';
import IconButton from '@mui/material/IconButton';
import Link from '@mui/material/Link';
import Toolbar from '@mui/material/Toolbar';
import Typography from '@mui/material/Typography';
import useMediaQuery from '@mui/material/useMediaQuery';
import type { Theme } from '@mui/material/styles';
import { Link as RouterLink, Outlet, ScrollRestoration } from 'react-router';
import { Navigation } from './Navigation';
import { UserMenu } from './UserMenu';
import { ColorModeToggle } from './theme/ColorModeToggle';

const drawerWidth = 30; // in units of the theme's spacing
const contentId = 'content';

/** The frame of every page: the bar at the top, the navigation and the page itself. */
export function AppShell() {
  const [isMenuOpen, setIsMenuOpen] = useState(false);
  const isWide = useMediaQuery((theme: Theme) => theme.breakpoints.up('lg'), { noSsr: true });
  return (
    <Box sx={{ display: 'flex' }}>
      <Link
        href={`#${contentId}`}
        sx={{
          position: 'fixed',
          zIndex: 'tooltip',
          p: 1,
          bgcolor: 'background.paper',
          '&:not(:focus)': { transform: 'translateY(-200%)' },
        }}
      >
        Skip to the content
      </Link>
      <AppBar
        position="fixed"
        sx={{
          zIndex: (theme) => theme.zIndex.drawer + 1,
          borderBottom: 1,
          borderColor: 'divider',
          bgcolor: 'background.paper',
        }}
      >
        <Toolbar sx={{ gap: 1 }}>
          {!isWide && (
            <IconButton
              aria-label="Open the navigation"
              edge="start"
              onClick={() => {
                setIsMenuOpen(true);
              }}
            >
              <Menu />
            </IconButton>
          )}
          <Typography
            component={RouterLink}
            to="/"
            variant="h6"
            sx={{ flexGrow: 1, color: 'inherit', textDecoration: 'none' }}
          >
            Nanaki
          </Typography>
          <Button
            component={RouterLink}
            to="/instances/new"
            variant="contained"
            startIcon={<Add />}
          >
            Provision
          </Button>
          <ColorModeToggle />
          <UserMenu />
        </Toolbar>
      </AppBar>
      <Drawer
        variant={isWide ? 'permanent' : 'temporary'}
        open={isMenuOpen}
        onClose={() => {
          setIsMenuOpen(false);
        }}
        sx={{
          flexShrink: 0,
          '&, & .MuiDrawer-paper': { width: (theme) => theme.spacing(drawerWidth) },
        }}
      >
        <Toolbar />
        <Navigation
          onNavigate={() => {
            setIsMenuOpen(false);
          }}
        />
      </Drawer>
      <Box
        component="main"
        id={contentId}
        tabIndex={-1}
        sx={{ flexGrow: 1, minWidth: 0, outline: 0 }}
      >
        <Toolbar />
        <Box sx={{ maxWidth: 1440, mx: 'auto', p: { xs: 2, md: 3 } }}>
          <Outlet />
        </Box>
      </Box>
      <ScrollRestoration />
    </Box>
  );
}
