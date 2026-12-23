import { useEffect, useState } from 'react';
import Check from '@mui/icons-material/Check';
import ContentCopy from '@mui/icons-material/ContentCopy';
import IconButton from '@mui/material/IconButton';
import Tooltip from '@mui/material/Tooltip';
import { useNotify } from './useNotify';

const feedbackMs = 2_000;

interface CopyButtonProps {
  /** What is copied. */
  text: string;
  /** What to call it, such as "host". */
  label: string;
}

/** Copies a text to the clipboard and says so. */
export function CopyButton({ text, label }: CopyButtonProps) {
  const notify = useNotify();
  const [isCopied, setIsCopied] = useState(false);
  useEffect(() => {
    if (!isCopied) {
      return;
    }
    const timer = window.setTimeout(() => {
      setIsCopied(false);
    }, feedbackMs);
    return () => {
      window.clearTimeout(timer);
    };
  }, [isCopied]);
  const copy = async () => {
    try {
      // Browsers offer the clipboard only to pages that were loaded over HTTPS.
      await navigator.clipboard.writeText(text);
      setIsCopied(true);
    } catch {
      notify.error('The browser did not allow copying. Select the text and copy it yourself.');
    }
  };
  return (
    <Tooltip title={isCopied ? 'Copied' : `Copy ${label}`}>
      <IconButton
        aria-label={isCopied ? 'Copied' : `Copy ${label}`}
        size="small"
        onClick={() => void copy()}
      >
        {isCopied ? <Check fontSize="small" color="success" /> : <ContentCopy fontSize="small" />}
      </IconButton>
    </Tooltip>
  );
}
