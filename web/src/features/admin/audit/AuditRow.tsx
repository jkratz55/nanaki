import { useId, useState } from 'react';
import KeyboardArrowDown from '@mui/icons-material/KeyboardArrowDown';
import KeyboardArrowRight from '@mui/icons-material/KeyboardArrowRight';
import IconButton from '@mui/material/IconButton';
import TableCell from '@mui/material/TableCell';
import TableRow from '@mui/material/TableRow';
import type { AuditEntry } from '@/api/generated';
import { StatusChip } from '@/components/StatusChip';
import { formatDateTime } from '@/lib/time';
import { AuditDetails } from './AuditDetails';
import { toTitle } from './auditNames';

interface AuditRowProps {
  entry: AuditEntry;
  /** Called when only the entries about an instance are wanted. */
  onChooseInstance: (instanceId: string) => void;
}

/** An entry, with everything about it in a second row once it is opened. */
export function AuditRow({ entry, onChooseInstance }: AuditRowProps) {
  const id = useId();
  const [isOpen, setIsOpen] = useState(false);
  const { at, actor, action, targetType, targetName, outcome } = entry;
  const border = isOpen ? { '& > td': { borderBottom: 0 } } : {};
  return (
    <>
      <TableRow hover sx={border}>
        <TableCell padding="checkbox">
          <IconButton
            size="small"
            aria-label={`Details of ${action}`}
            aria-expanded={isOpen}
            {...(isOpen && { 'aria-controls': id })}
            onClick={() => {
              setIsOpen(!isOpen);
            }}
          >
            {isOpen ? (
              <KeyboardArrowDown fontSize="small" />
            ) : (
              <KeyboardArrowRight fontSize="small" />
            )}
          </IconButton>
        </TableCell>
        <TableCell sx={{ whiteSpace: 'nowrap' }}>{formatDateTime(at)}</TableCell>
        <TableCell>{actor.email === 'system' ? 'Nanaki' : actor.email}</TableCell>
        <TableCell sx={{ fontFamily: (theme) => theme.typography.fontFamilyCode }}>
          {action}
        </TableCell>
        {/* Wide enough on a phone, where the table scrolls. */}
        <TableCell sx={{ minWidth: (theme) => theme.spacing(25), overflowWrap: 'break-word' }}>
          {toTitle(targetType)} {targetName}
        </TableCell>
        <TableCell>
          <StatusChip status={outcome} />
        </TableCell>
      </TableRow>
      {isOpen && (
        <TableRow id={id}>
          <TableCell />
          <TableCell colSpan={5} sx={{ pb: 3 }}>
            <AuditDetails entry={entry} onChooseInstance={onChooseInstance} />
          </TableCell>
        </TableRow>
      )}
    </>
  );
}
