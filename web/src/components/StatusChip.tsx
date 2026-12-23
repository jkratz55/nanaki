import Block from '@mui/icons-material/Block';
import CheckCircle from '@mui/icons-material/CheckCircle';
import ErrorIcon from '@mui/icons-material/Error';
import Warning from '@mui/icons-material/Warning';
import Chip from '@mui/material/Chip';
import CircularProgress from '@mui/material/CircularProgress';
import { statuses, type Status } from './statuses';

const looks = {
  success: { color: 'success', icon: <CheckCircle /> },
  // Decoration: the label says the same.
  progress: {
    color: 'info',
    icon: <CircularProgress size={14} thickness={5} color="inherit" enableTrackSlot aria-hidden />,
  },
  warning: { color: 'warning', icon: <Warning /> },
  error: { color: 'error', icon: <ErrorIcon /> },
  inactive: { color: 'default', icon: <Block /> },
} as const;

interface StatusChipProps {
  status: Status;
}

/** The status of an instance, a change request or an operation, as colour, icon and text. */
export function StatusChip({ status }: StatusChipProps) {
  const { label, tone } = statuses[status];
  const { color, icon } = looks[tone];
  return <Chip label={label} color={color} icon={icon} variant="outlined" />;
}
