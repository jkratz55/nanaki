import type { ReactNode } from 'react';
import CheckCircleOutlined from '@mui/icons-material/CheckCircleOutlined';
import ErrorOutlined from '@mui/icons-material/ErrorOutlined';
import HelpOutlined from '@mui/icons-material/HelpOutlined';
import List from '@mui/material/List';
import ListItem from '@mui/material/ListItem';
import ListItemIcon from '@mui/material/ListItemIcon';
import ListItemText from '@mui/material/ListItemText';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import type { InstanceCondition, InstanceDetail } from '@/api/generated';
import { DetailCard } from '@/components/DetailCard';
import { RelativeTime } from '@/components/RelativeTime';
import { StatusChip } from '@/components/StatusChip';
import { toWords } from '@/lib/format';

interface StatusCardProps {
  instance: InstanceDetail;
}

const icons: Record<InstanceCondition['status'], ReactNode> = {
  True: <CheckCircleOutlined color="success" titleAccess="Yes" />,
  False: <ErrorOutlined color="warning" titleAccess="No" />,
  Unknown: <HelpOutlined color="disabled" titleAccess="Not known" />,
};

/** Says how the instance is and why. */
export function StatusCard({ instance }: StatusCardProps) {
  const { status, statusMessage, conditions, observedAt } = instance;
  return (
    <DetailCard title="Status">
      <Stack direction="row" sx={{ alignItems: 'center', gap: 1.5 }}>
        <StatusChip status={status} />
        <Typography variant="body2" sx={{ overflowWrap: 'anywhere' }}>
          {statusMessage}
        </Typography>
      </Stack>
      {conditions.length > 0 && (
        <List dense aria-label="Conditions">
          {conditions.map(({ type, status: isMet, reason, message, lastTransitionTime }) => (
            <ListItem key={type} disableGutters alignItems="flex-start">
              <ListItemIcon sx={{ minWidth: (theme) => theme.spacing(4.5) }}>
                {icons[isMet]}
              </ListItemIcon>
              <ListItemText
                primary={
                  <>
                    {toWords(type)}
                    {lastTransitionTime !== null && (
                      <Typography component="span" variant="caption" color="textSecondary">
                        {' · '}
                        <RelativeTime at={lastTransitionTime} />
                      </Typography>
                    )}
                  </>
                }
                secondary={explain(type, reason, message)}
                slotProps={{ secondary: { sx: { overflowWrap: 'anywhere' } } }}
              />
            </ListItem>
          ))}
        </List>
      )}
      <Typography variant="caption" color="textSecondary" component="p" sx={{ mt: 1 }}>
        {observedAt === null ? (
          'Not seen in the cluster yet'
        ) : (
          <>
            Last change seen <RelativeTime at={observedAt} />
          </>
        )}
      </Typography>
    </DetailCard>
  );
}

/** Returns why a condition is met or not. "Ready: Ready" would say nothing. */
function explain(type: string, reason: string, message: string): string {
  return [reason === type ? '' : toWords(reason), message].filter((text) => text !== '').join(': ');
}
