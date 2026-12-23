import Button from '@mui/material/Button';
import CircularProgress from '@mui/material/CircularProgress';
import type { ActiveOperation } from '@/api/generated';
import { operationNames } from './operationNames';

interface ActiveOperationButtonProps {
  operation: ActiveOperation;
  onClick: () => void;
}

/** Says that something is being done to an instance, no matter by whom, and shows more. */
export function ActiveOperationButton({ operation, onClick }: ActiveOperationButtonProps) {
  return (
    <Button
      color="info"
      size="small"
      onClick={onClick}
      startIcon={<CircularProgress size="1em" color="inherit" enableTrackSlot aria-hidden />}
    >
      {`${operationNames[operation.kind]} in progress`}
    </Button>
  );
}
