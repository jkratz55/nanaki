import { useEffect, useState } from 'react';
import Visibility from '@mui/icons-material/Visibility';
import VisibilityOff from '@mui/icons-material/VisibilityOff';
import IconButton from '@mui/material/IconButton';
import InputAdornment from '@mui/material/InputAdornment';
import TextField from '@mui/material/TextField';
import Tooltip from '@mui/material/Tooltip';
import { useMutation } from '@tanstack/react-query';
import { CopyButton } from './CopyButton';
import { useNotify } from './useNotify';

/** How long a secret can be seen. */
const visibleMs = 30_000;

interface SecretFieldProps {
  label: string;
  /** Fetches the secret. Every call may be recorded, so it is made only when the user asks. */
  reveal: () => Promise<string>;
}

/**
 * A secret that is fetched when the user wants to see it, and forgotten after 30 seconds. It
 * exists nowhere but in the state of this component.
 */
export function SecretField({ label, reveal }: SecretFieldProps) {
  const notify = useNotify();
  const [secret, setSecret] = useState<string | null>(null);
  const request = useMutation({
    // Returns nothing, because the mutation cache would keep the secret.
    mutationFn: async () => {
      setSecret(await reveal());
    },
    onError: notify.failure,
  });
  useEffect(() => {
    if (secret === null) {
      return;
    }
    const timer = window.setTimeout(() => {
      setSecret(null);
    }, visibleMs);
    return () => {
      window.clearTimeout(timer);
    };
  }, [secret]);
  const isHidden = secret === null;
  const name = label.toLowerCase();
  const action = isHidden ? `Show ${name}` : `Hide ${name}`;
  return (
    <TextField
      label={label}
      value={isHidden ? '••••••••••••' : secret}
      fullWidth
      helperText={isHidden ? undefined : 'Hidden again after 30 seconds'}
      slotProps={{
        input: {
          readOnly: true,
          sx: { fontFamily: (theme) => theme.typography.fontFamilyCode },
          endAdornment: (
            <InputAdornment position="end">
              {!isHidden && <CopyButton text={secret} label={name} />}
              <Tooltip title={action}>
                <span>
                  <IconButton
                    aria-label={action}
                    size="small"
                    loading={request.isPending}
                    onClick={() => {
                      if (isHidden) {
                        request.mutate();
                      } else {
                        setSecret(null);
                      }
                    }}
                  >
                    {isHidden ? (
                      <Visibility fontSize="small" />
                    ) : (
                      <VisibilityOff fontSize="small" />
                    )}
                  </IconButton>
                </span>
              </Tooltip>
            </InputAdornment>
          ),
        },
        htmlInput: { autoComplete: 'off', spellCheck: false },
      }}
    />
  );
}
