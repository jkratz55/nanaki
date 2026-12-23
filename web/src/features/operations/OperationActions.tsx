import { useState } from 'react';
import DeleteSweepOutlined from '@mui/icons-material/DeleteSweepOutlined';
import RestartAlt from '@mui/icons-material/RestartAlt';
import Button from '@mui/material/Button';
import Tooltip from '@mui/material/Tooltip';
import { FlushDialog } from './FlushDialog';
import { operationNames } from './operationNames';
import { RestartDialog } from './RestartDialog';
import type { StartDialogProps } from './StartOperationDialog';

const actions = [
  { kind: 'restart', label: 'Restart', icon: <RestartAlt />, Dialog: RestartDialog },
  { kind: 'flush', label: 'Flush', icon: <DeleteSweepOutlined />, Dialog: FlushDialog },
] as const;

type OperationActionsProps = Pick<StartDialogProps, 'instance' | 'onStarted'>;

/** Buttons to restart and to empty an instance, for those who may. */
export function OperationActions({ instance, onStarted }: OperationActionsProps) {
  const [open, setOpen] = useState<'restart' | 'flush' | null>(null);
  const { activeOperation, permissions } = instance;
  // The Portal does one thing at a time.
  const obstacle =
    activeOperation === null ? '' : `${operationNames[activeOperation.kind]} in progress`;
  return actions.map(({ kind, label, icon, Dialog }) => (
    <span key={kind}>
      {permissions.operate && (
        <Tooltip title={obstacle}>
          {/* A disabled button has no tooltip of its own. */}
          <span>
            <Button
              variant="outlined"
              startIcon={icon}
              disabled={obstacle !== ''}
              onClick={() => {
                setOpen(kind);
              }}
            >
              {label}
            </Button>
          </span>
        </Tooltip>
      )}
      <Dialog
        instance={instance}
        isOpen={open === kind}
        onClose={() => {
          setOpen(null);
        }}
        onStarted={onStarted}
      />
    </span>
  ));
}
