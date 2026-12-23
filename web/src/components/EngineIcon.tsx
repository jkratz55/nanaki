import SvgIcon, { type SvgIconProps } from '@mui/material/SvgIcon';
import type { Engine } from '@/api/generated';
import { engineNames } from './engineNames';

// Our own drawings, not the trademarks of the products.
const drawings = {
  redis: (
    <path d="M12 3 2 7.5 12 12l10-4.5L12 3ZM2 11.2v1.8l10 4.5L22 13v-1.8l-10 4.5-10-4.5Zm0 5v1.8L12 22.500l10-4.500v-1.800L12 20.7 2 16.200Z" />
  ),
  dragonfly: (
    <path d="M12 2a2 2 0 0 0-1.3 3.500l.4 2.400C8 6 4 5.3 2 6.500c.5 2.5 4.5 4 8.8 3.8-3.3.7-6 2.4-6.3 4.7 2.5.5 5.3-1.1 6.8-3.400L11.5 21a.5.5 0 0 0 1 0l.2-9.400c1.5 2.3 4.3 3.9 6.8 3.4-.3-2.3-3-4-6.3-4.7 4.3.2 8.3-1.3 8.8-3.8-2-1.2-6-.5-9.1 1.400l.4-2.400A2 2 0 0 0 12 2Z" />
  ),
} satisfies Record<Engine, unknown>;

interface EngineIconProps extends Pick<SvgIconProps, 'fontSize'> {
  engine: Engine;
  /** Set it if the name of the engine is written next to the icon. */
  isDecorative?: boolean;
}

/** The symbol of an engine. */
export function EngineIcon({ engine, isDecorative = false, fontSize = 'small' }: EngineIconProps) {
  return (
    <SvgIcon fontSize={fontSize} {...(!isDecorative && { titleAccess: engineNames[engine] })}>
      {drawings[engine]}
    </SvgIcon>
  );
}
