import { useState, type ReactNode } from 'react';
import BoltOutlined from '@mui/icons-material/BoltOutlined';
import DifferenceOutlined from '@mui/icons-material/DifferenceOutlined';
import HistoryOutlined from '@mui/icons-material/HistoryOutlined';
import ShieldOutlined from '@mui/icons-material/ShieldOutlined';
import Link from '@mui/material/Link';
import List from '@mui/material/List';
import ListItem from '@mui/material/ListItem';
import ListItemIcon from '@mui/material/ListItemIcon';
import ListItemText from '@mui/material/ListItemText';
import Pagination from '@mui/material/Pagination';
import Skeleton from '@mui/material/Skeleton';
import { Link as RouterLink } from 'react-router';
import type { Activity, InstanceDetail } from '@/api/generated';
import { EmptyState } from '@/components/EmptyState';
import { QueryBoundary } from '@/components/QueryBoundary';
import { RelativeTime } from '@/components/RelativeTime';
import { useInstanceActivity } from '../../hooks/useInstanceActivity';

interface ActivityTabProps {
  instance: InstanceDetail;
}

const icons: Record<Activity['type'], ReactNode> = {
  change_request: <DifferenceOutlined titleAccess="Change" />,
  operation: <BoltOutlined titleAccess="Operation" />,
  audit: <ShieldOutlined titleAccess="Access" />,
};

/** What has happened to the instance, the latest first. */
export function ActivityTab({ instance }: ActivityTabProps) {
  const [page, setPage] = useState(1);
  const activity = useInstanceActivity(instance.id, page);
  return (
    <QueryBoundary
      query={activity}
      skeleton={<Skeleton variant="rounded" sx={{ height: (theme) => theme.spacing(40) }} />}
    >
      {({ items, total, pageSize }) =>
        total === 0 ? (
          <EmptyState
            icon={<HistoryOutlined />}
            title="Nothing has happened yet"
            description="Changes, restarts and password reveals will appear here."
          />
        ) : (
          <>
            <List aria-label="Activity">
              {items.map(({ type, at, actor, summary, ref }) => (
                <ListItem key={`${type}-${ref.id}`} divider>
                  <ListItemIcon>{icons[type]}</ListItemIcon>
                  <ListItemText
                    primary={
                      type === 'change_request' ? (
                        <Link component={RouterLink} to={`/changes/${ref.id}`}>
                          {summary}
                        </Link>
                      ) : (
                        summary
                      )
                    }
                    secondary={
                      <>
                        <span title={actor.email}>{actor.name}</span>
                        {' · '}
                        <RelativeTime at={at} />
                      </>
                    }
                  />
                </ListItem>
              ))}
            </List>
            {total > pageSize && (
              <Pagination
                count={Math.ceil(total / pageSize)}
                page={page}
                onChange={(_, next) => {
                  setPage(next);
                }}
                sx={{ mt: 2 }}
              />
            )}
          </>
        )
      }
    </QueryBoundary>
  );
}
