import List from '@mui/material/List';
import ListItemButton from '@mui/material/ListItemButton';
import ListItemText from '@mui/material/ListItemText';
import type { DiagnosticKind } from '@/api/generated';
import { diagnosticKinds } from './diagnosticKinds';

interface DiagnosticListProps {
  kinds: readonly DiagnosticKind[];
  selected: DiagnosticKind;
  onSelect: (kind: DiagnosticKind) => void;
}

const itemStyle = { borderRadius: 1, flexGrow: 0, width: { xs: 'auto', md: '100%' } };

/** What can be looked at. */
export function DiagnosticList({ kinds, selected, onSelect }: DiagnosticListProps) {
  return (
    <List
      component="nav"
      aria-label="Diagnostics"
      dense
      disablePadding
      // Next to each other where it is above the rest.
      sx={{ display: { xs: 'flex', md: 'block' }, flexWrap: 'wrap' }}
    >
      {kinds.map((kind) => (
        <ListItemButton
          key={kind}
          selected={kind === selected}
          aria-current={kind === selected}
          onClick={() => {
            onSelect(kind);
          }}
          sx={itemStyle}
        >
          <ListItemText>{diagnosticKinds[kind].label}</ListItemText>
        </ListItemButton>
      ))}
      {!kinds.includes('latency') && (
        <ListItemButton
          disabled
          // The explanation has to be readable.
          sx={{ ...itemStyle, '&.Mui-disabled': { opacity: 1, color: 'text.disabled' } }}
        >
          <ListItemText secondary="Dragonfly has no such report. Run Info and look for LATENCYSTATS.">
            {diagnosticKinds.latency.label}
          </ListItemText>
        </ListItemButton>
      )}
    </List>
  );
}
