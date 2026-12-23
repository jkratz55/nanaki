import Add from '@mui/icons-material/Add';
import Button from '@mui/material/Button';

interface NewButtonProps {
  /** What is created, such as "New version". */
  label: string;
  onClick: () => void;
}

/** Opens the dialog that creates something. */
export function NewButton({ label, onClick }: NewButtonProps) {
  return (
    <Button variant="contained" startIcon={<Add />} onClick={onClick}>
      {label}
    </Button>
  );
}
