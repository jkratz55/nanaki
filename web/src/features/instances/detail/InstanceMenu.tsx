import { useId, useState } from 'react';
import DeleteOutlined from '@mui/icons-material/DeleteOutlined';
import MoreVert from '@mui/icons-material/MoreVert';
import OpenInNew from '@mui/icons-material/OpenInNew';
import IconButton from '@mui/material/IconButton';
import ListItemIcon from '@mui/material/ListItemIcon';
import ListItemText from '@mui/material/ListItemText';
import Menu from '@mui/material/Menu';
import MenuItem from '@mui/material/MenuItem';
import type { InstanceDetail } from '@/api/generated';
import { DeleteInstanceDialog } from './DeleteInstanceDialog';
import { isWaitingToMerge } from './isWaitingToMerge';

interface InstanceMenuProps {
  instance: InstanceDetail;
}

/** What is done less often with an instance. */
export function InstanceMenu({ instance }: InstanceMenuProps) {
  const id = useId();
  const [anchor, setAnchor] = useState<HTMLElement | null>(null);
  const [isDeleting, setIsDeleting] = useState(false);
  const { permissions, links } = instance;
  const isWaiting = isWaitingToMerge(instance);
  const close = () => {
    setAnchor(null);
  };
  return (
    <>
      {(permissions.delete || links.grafana !== null) && (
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
              setIsDeleting(true);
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
      <DeleteInstanceDialog
        instance={instance}
        isOpen={isDeleting}
        onClose={() => {
          setIsDeleting(false);
        }}
      />
    </>
  );
}
