import DeleteOutlined from '@mui/icons-material/DeleteOutlined';
import Box from '@mui/material/Box';
import IconButton from '@mui/material/IconButton';
import Stack from '@mui/material/Stack';
import Tooltip from '@mui/material/Tooltip';
import Typography from '@mui/material/Typography';
import type { CatalogConfigKey } from '@/api/generated';
import { ConfigValueInput } from './ConfigValueInput';

interface ConfigRowProps {
  index: number;
  /** The setting. */
  name: string;
  /** What the catalog knows about it, or undefined if it can no longer be chosen. */
  entry: CatalogConfigKey | undefined;
  onRemove: () => void;
}

/** A setting and its value. */
export function ConfigRow({ index, name, entry, onRemove }: ConfigRowProps) {
  return (
    <Stack direction="row" sx={{ gap: 2, alignItems: 'flex-start' }}>
      <Box sx={{ flex: 1, minWidth: 0, pt: 1 }}>
        <Typography component="code" variant="body2" sx={{ overflowWrap: 'anywhere' }}>
          {name}
        </Typography>
        <Typography variant="caption" component="p" color="textSecondary">
          {entry?.description ?? 'Can no longer be chosen'}
        </Typography>
      </Box>
      <Box sx={{ flex: 1, minWidth: 0 }}>
        <ConfigValueInput index={index} name={name} entry={entry} />
      </Box>
      <Tooltip title={`Remove ${name}`}>
        <IconButton onClick={onRemove} aria-label={`Remove ${name}`}>
          <DeleteOutlined />
        </IconButton>
      </Tooltip>
    </Stack>
  );
}
