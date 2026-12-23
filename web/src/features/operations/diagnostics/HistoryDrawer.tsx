import { useId } from 'react';
import Box from '@mui/material/Box';
import Button from '@mui/material/Button';
import Drawer from '@mui/material/Drawer';
import List from '@mui/material/List';
import ListItemButton from '@mui/material/ListItemButton';
import ListItemText from '@mui/material/ListItemText';
import Skeleton from '@mui/material/Skeleton';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import type { DiagnosticKind } from '@/api/generated';
import { QueryBoundary } from '@/components/QueryBoundary';
import { RelativeTime } from '@/components/RelativeTime';
import { StatusChip } from '@/components/StatusChip';
import { useDiagnosticHistory } from '../hooks/useDiagnosticHistory';
import { diagnosticKinds } from './diagnosticKinds';

interface HistoryDrawerProps {
  instanceId: string;
  isOpen: boolean;
  onClose: () => void;
  onSelect: (kind: DiagnosticKind, operationId: string) => void;
}

/** The latest diagnostics of an instance, no matter who has run them. */
export function HistoryDrawer({ instanceId, isOpen, onClose, onSelect }: HistoryDrawerProps) {
  const id = useId();
  const history = useDiagnosticHistory(instanceId, isOpen);
  return (
    <Drawer
      anchor="right"
      open={isOpen}
      onClose={onClose}
      // The bar of the application is above the usual drawer.
      sx={{ zIndex: 'modal' }}
      slotProps={{ paper: { role: 'dialog', 'aria-labelledby': id } }}
    >
      <Box sx={{ width: (theme) => theme.spacing(45), maxWidth: '100vw', p: 2 }}>
        <Stack direction="row" sx={{ justifyContent: 'space-between', alignItems: 'center' }}>
          <Typography id={id} component="h2" variant="subtitle1">
            Latest diagnostics
          </Typography>
          <Button onClick={onClose}>Close</Button>
        </Stack>
        <QueryBoundary query={history} skeleton={<Skeleton variant="rounded" />}>
          {({ items }) =>
            items.length === 0 ? (
              <Typography variant="body2" color="textSecondary">
                Nobody has looked into this instance lately.
              </Typography>
            ) : (
              <List dense>
                {items.map(({ id: operationId, params, status, requestedBy, createdAt }) => {
                  const kind = params.diagnostic ?? 'info';
                  return (
                    <ListItemButton
                      key={operationId}
                      divider
                      onClick={() => {
                        onSelect(kind, operationId);
                      }}
                    >
                      <ListItemText
                        primary={diagnosticKinds[kind].label}
                        secondary={
                          <>
                            {requestedBy !== null && `${requestedBy.name} · `}
                            <RelativeTime at={createdAt} />
                          </>
                        }
                      />
                      <StatusChip status={status} />
                    </ListItemButton>
                  );
                })}
              </List>
            )
          }
        </QueryBoundary>
      </Box>
    </Drawer>
  );
}
