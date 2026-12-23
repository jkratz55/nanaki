import FactCheckOutlined from '@mui/icons-material/FactCheckOutlined';
import Button from '@mui/material/Button';
import { EmptyState } from '@/components/EmptyState';
import { isFiltered, noFilters, type ChangesView } from './changesView';

interface NoChangesProps {
  view: ChangesView;
  onChange: (change: Partial<ChangesView>) => void;
}

/** Shown instead of rows: either there are no changes, or none that the user is looking for. */
export function NoChanges({ view, onChange }: NoChangesProps) {
  if (!isFiltered(view)) {
    return (
      <EmptyState
        icon={<FactCheckOutlined />}
        title="No changes yet"
        description="Whenever somebody creates, changes or deletes an instance, it appears here."
      />
    );
  }
  return (
    <EmptyState
      icon={<FactCheckOutlined />}
      title={
        view.needsApproval
          ? 'Nothing is waiting for your approval'
          : 'No changes match these filters'
      }
      action={
        <Button
          onClick={() => {
            onChange(noFilters);
          }}
        >
          Show all changes
        </Button>
      }
    />
  );
}
