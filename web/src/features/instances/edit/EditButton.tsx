import { useState } from 'react';
import EditOutlined from '@mui/icons-material/EditOutlined';
import Button from '@mui/material/Button';
import Tooltip from '@mui/material/Tooltip';
import type { InstanceDetail } from '@/api/generated';
import { isWaitingToMerge } from '../detail/isWaitingToMerge';
import { EditInstanceDialog } from './EditInstanceDialog';

interface EditButtonProps {
  instance: InstanceDetail;
}

/** Opens the dialog that changes the instance, for those who may. */
export function EditButton({ instance }: EditButtonProps) {
  const [isOpen, setIsOpen] = useState(false);
  const isWaiting = isWaitingToMerge(instance);
  return (
    <>
      {instance.permissions.update && (
        <Tooltip title={isWaiting ? 'Another change is waiting to be merged' : ''}>
          {/* A disabled button has no tooltip of its own. */}
          <span>
            <Button
              variant="outlined"
              startIcon={<EditOutlined />}
              disabled={isWaiting}
              onClick={() => {
                setIsOpen(true);
              }}
            >
              Edit
            </Button>
          </span>
        </Tooltip>
      )}
      {/* Stays, with what the user has entered, even if the button disappears. */}
      <EditInstanceDialog
        instance={instance}
        isOpen={isOpen}
        onClose={() => {
          setIsOpen(false);
        }}
      />
    </>
  );
}
