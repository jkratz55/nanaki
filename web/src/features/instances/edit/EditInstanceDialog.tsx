import { useId, useMemo, useState } from 'react';
import Dialog from '@mui/material/Dialog';
import DialogTitle from '@mui/material/DialogTitle';
import Skeleton from '@mui/material/Skeleton';
import useMediaQuery from '@mui/material/useMediaQuery';
import type { InstanceDetail } from '@/api/generated';
import { QueryBoundary } from '@/components/QueryBoundary';
import { valuesOf } from '../form/instanceValues';
import { useFormCatalog } from '../form/useFormCatalog';
import { useInstance } from '../hooks/useInstance';
import { EditInstanceForm } from './EditInstanceForm';

interface EditInstanceDialogProps {
  instance: InstanceDetail;
  isOpen: boolean;
  onClose: () => void;
}

/** Changes an instance (SPEC §15.7.3). */
export function EditInstanceDialog({ instance, isOpen, onClose }: EditInstanceDialogProps) {
  const id = useId();
  const isSmall = useMediaQuery((theme) => theme.breakpoints.down('md'));
  return (
    // Only its buttons close it: a click next to it would throw away what was entered.
    <Dialog open={isOpen} fullWidth maxWidth="md" fullScreen={isSmall} aria-labelledby={id}>
      <DialogTitle id={id}>{`Edit ${instance.name}`}</DialogTitle>
      <Content instance={instance} onClose={onClose} />
    </Dialog>
  );
}

/** Exists only while the dialog is open, so that it always begins with the current state. */
function Content({ instance, onClose }: Omit<EditInstanceDialogProps, 'isOpen'>) {
  const catalog = useFormCatalog();
  const { refetch } = useInstance(instance.id);
  // The instance may change behind the dialog. The user decides when to begin again.
  const [base, setBase] = useState(instance);
  const before = useMemo(() => valuesOf(base), [base]);
  if (before === null) {
    return null;
  }
  return (
    <QueryBoundary
      query={catalog}
      skeleton={<Skeleton variant="rounded" sx={{ m: 3, height: (theme) => theme.spacing(60) }} />}
    >
      {(loaded) => (
        <EditInstanceForm
          key={base.desiredSpecEtag}
          instance={base}
          before={before}
          catalog={loaded}
          onReload={() => {
            void refetch().then(({ data }) => {
              if (data !== undefined) {
                setBase(data);
              }
            });
          }}
          onClose={onClose}
        />
      )}
    </QueryBoundary>
  );
}
