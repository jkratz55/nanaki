import Box from '@mui/material/Box';
import Tooltip from '@mui/material/Tooltip';
import { formatDateTime, formatRelative } from '@/lib/time';
import { useNow } from '@/lib/useNow';

interface RelativeTimeProps {
  /** An RFC 3339 time, as the API returns it. */
  at: string;
}

/** How long ago something happened. The tooltip has the exact time. */
export function RelativeTime({ at }: RelativeTimeProps) {
  const now = useNow();
  return (
    <Tooltip title={formatDateTime(at)}>
      <Box component="time" dateTime={at} sx={{ whiteSpace: 'nowrap' }}>
        {formatRelative(at, now)}
      </Box>
    </Tooltip>
  );
}
