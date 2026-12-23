import { useState } from 'react';
import WrapText from '@mui/icons-material/WrapText';
import Box from '@mui/material/Box';
import IconButton from '@mui/material/IconButton';
import Tooltip from '@mui/material/Tooltip';
import { CopyButton } from './CopyButton';

interface CodeBlockProps {
  code: string;
  /** What it is, such as "command". */
  label: string;
  /** Whether it is prose, of which no line should have to be scrolled. */
  isProse?: boolean;
}

/** Commands, manifests or logs, with buttons to copy them and to wrap long lines. */
export function CodeBlock({ code, label, isProse = false }: CodeBlockProps) {
  const [isWrapped, setIsWrapped] = useState(isProse);
  return (
    <Box
      sx={{
        display: 'flex',
        alignItems: 'flex-start',
        border: 1,
        borderColor: 'divider',
        borderRadius: 1,
        bgcolor: 'background.default',
      }}
    >
      <Box
        component="pre"
        // Long lines are scrolled, which must be possible with the keyboard too.
        tabIndex={0}
        role="region"
        aria-label={label}
        sx={{
          flexGrow: 1,
          minWidth: 0,
          maxHeight: '60vh',
          m: 0,
          p: 1.5,
          overflow: 'auto',
          typography: 'body2',
          fontFamily: (theme) => theme.typography.fontFamilyCode,
          whiteSpace: isWrapped ? 'pre-wrap' : 'pre',
          overflowWrap: isWrapped ? 'anywhere' : 'normal',
        }}
      >
        {code}
      </Box>
      <Box sx={{ flexShrink: 0, p: 0.75 }}>
        <Tooltip title="Wrap long lines">
          <IconButton
            aria-label="Wrap long lines"
            aria-pressed={isWrapped}
            color={isWrapped ? 'primary' : 'default'}
            size="small"
            onClick={() => {
              setIsWrapped(!isWrapped);
            }}
          >
            <WrapText fontSize="small" />
          </IconButton>
        </Tooltip>
        <CopyButton text={code} label={label} />
      </Box>
    </Box>
  );
}
