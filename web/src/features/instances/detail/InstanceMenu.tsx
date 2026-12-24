import { useId, useState } from 'react';
import GroupsOutlined from '@mui/icons-material/GroupsOutlined';
import DeleteOutlined from '@mui/icons-material/DeleteOutlined';
import MoreVert from '@mui/icons-material/MoreVert';
import KeyOutlined from '@mui/icons-material/KeyOutlined';
import OpenInNew from '@mui/icons-material/OpenInNew';
import SettingsOutlined from '@mui/icons-material/SettingsOutlined';
import IconButton from '@mui/material/IconButton';
import ListItemIcon from '@mui/material/ListItemIcon';
import ListItemText from '@mui/material/ListItemText';
import Menu from '@mui/material/Menu';
import MenuItem from '@mui/material/MenuItem';
import type { InstanceDetail, Operation } from '@/api/generated';
import { operationNames, RotateDialog } from '@/features/operations';
import { useSession } from '@/app/session/useSession';
import { ApplySettingsDialog } from './ApplySettingsDialog';
import { AssignTeamDialog } from './AssignTeamDialog';
import { DeleteInstanceDialog } from './DeleteInstanceDialog';
import { isWaitingToMerge } from './isWaitingToMerge';

interface InstanceMenuProps {
  instance: InstanceDetail;
  onOperationStarted: (operation: Operation) => void;
}

/** What is done less often with an instance. */
export function InstanceMenu({ instance, onOperationStarted }: InstanceMenuProps) {
  const id = useId();
  const [anchor, setAnchor] = useState<HTMLElement | null>(null);
  const [open, setOpen] = useState<'rotate' | 'assign' | 'apply' | 'delete' | null>(null);
  const { user } = useSession();
  const { permissions, links, activeOperation } = instance;
  const isWaiting = isWaitingToMerge(instance);
  const canApplySettings = user.isAdmin && permissions.update;
  const hasActions =
    canApplySettings ||
    permissions.delete ||
    permissions.rotateCredentials ||
    permissions.assignTeam ||
    links.grafana !== null;
  const close = () => {
    setAnchor(null);
  };
  const closeDialog = () => {
    setOpen(null);
  };
  return (
    <>
      {hasActions && (
        <IconButton
          aria-label="More actions"
          aria-haspopup="menu"
          aria-controls={anchor === null ? undefined : id}
          onClick={(event) => {
            setAnchor(event.currentTarget);
          }}
        >
          <MoreVert />
        </IconButton>
      )}
      <Menu id={id} anchorEl={anchor} open={anchor !== null} onClose={close}>
        {permissions.rotateCredentials && (
          <MenuItem
            disabled={activeOperation !== null}
            onClick={() => {
              close();
              setOpen('rotate');
            }}
          >
            <ListItemIcon>
              <KeyOutlined />
            </ListItemIcon>
            <ListItemText
              secondary={
                activeOperation === null
                  ? ''
                  : `${operationNames[activeOperation.kind]} in progress`
              }
            >
              Rotate password
            </ListItemText>
          </MenuItem>
        )}
        {permissions.assignTeam && (
          <MenuItem
            onClick={() => {
              close();
              setOpen('assign');
            }}
          >
            <ListItemIcon>
              <GroupsOutlined />
            </ListItemIcon>
            <ListItemText>Assign team</ListItemText>
          </MenuItem>
        )}
        {canApplySettings && (
          <MenuItem
            disabled={isWaiting}
            onClick={() => {
              close();
              setOpen('apply');
            }}
          >
            <ListItemIcon>
              <SettingsOutlined />
            </ListItemIcon>
            <ListItemText secondary={isWaiting ? 'Another change is waiting to be merged' : ''}>
              Apply environment settings
            </ListItemText>
          </MenuItem>
        )}
        {links.grafana !== null && (
          <MenuItem
            component="a"
            href={links.grafana}
            target="_blank"
            rel="noopener"
            onClick={close}
          >
            <ListItemIcon>
              <OpenInNew />
            </ListItemIcon>
            <ListItemText>Open in Grafana</ListItemText>
          </MenuItem>
        )}
        {permissions.delete && (
          <MenuItem
            disabled={isWaiting}
            onClick={() => {
              close();
              setOpen('delete');
            }}
          >
            <ListItemIcon>
              <DeleteOutlined color="error" />
            </ListItemIcon>
            <ListItemText secondary={isWaiting ? 'Another change is waiting to be merged' : ''}>
              Delete
            </ListItemText>
          </MenuItem>
        )}
      </Menu>
      <RotateDialog
        instance={instance}
        isOpen={open === 'rotate'}
        onClose={closeDialog}
        onStarted={onOperationStarted}
      />
      <AssignTeamDialog instance={instance} isOpen={open === 'assign'} onClose={closeDialog} />
      <ApplySettingsDialog instance={instance} isOpen={open === 'apply'} onClose={closeDialog} />
      <DeleteInstanceDialog instance={instance} isOpen={open === 'delete'} onClose={closeDialog} />
    </>
  );
}
