import Edit from '@mui/icons-material/Edit';
import IconButton from '@mui/material/IconButton';
import Tooltip from '@mui/material/Tooltip';

interface EditRowButtonProps {
  /** What the row is about. */
  name: string;
  onClick: () => void;
}

/** Opens the dialog for the row of a table. */
export function EditRowButton({ name, onClick }: EditRowButtonProps) {
  return (
    <Tooltip title="Edit">
      <IconButton size="small" aria-label={`Edit ${name}`} onClick={onClick}>
        <Edit fontSize="small" />
      </IconButton>
    </Tooltip>
  );
}
