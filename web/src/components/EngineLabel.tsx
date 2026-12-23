import Stack from '@mui/material/Stack';
import type { Engine } from '@/api/generated';
import { EngineIcon } from './EngineIcon';
import { engineNames } from './engineNames';

interface EngineLabelProps {
  engine: Engine;
  /** Such as "8.2.1". */
  version?: string;
}

/** The symbol and the name of an engine, and optionally its version. */
export function EngineLabel({ engine, version }: EngineLabelProps) {
  return (
    <Stack component="span" direction="row" sx={{ alignItems: 'center', gap: 0.75 }}>
      <EngineIcon engine={engine} isDecorative />
      <span>
        {version === undefined ? engineNames[engine] : `${engineNames[engine]} ${version}`}
      </span>
    </Stack>
  );
}
