import DarkModeOutlined from '@mui/icons-material/DarkModeOutlined';
import LightModeOutlined from '@mui/icons-material/LightModeOutlined';
import SettingsBrightnessOutlined from '@mui/icons-material/SettingsBrightnessOutlined';
import IconButton from '@mui/material/IconButton';
import Tooltip from '@mui/material/Tooltip';
import { useColorScheme } from '@mui/material/styles';

const modes = {
  system: { next: 'light', label: 'as on this device', Icon: SettingsBrightnessOutlined },
  light: { next: 'dark', label: 'light', Icon: LightModeOutlined },
  dark: { next: 'system', label: 'dark', Icon: DarkModeOutlined },
} as const;

/** Switches between the colours of the device, light and dark. The browser remembers it. */
export function ColorModeToggle() {
  const { mode = 'system', setMode } = useColorScheme();
  const { next, label, Icon } = modes[mode];
  const text = `Colours: ${label}. Switch to ${modes[next].label}`;
  return (
    <Tooltip title={text}>
      <IconButton
        aria-label={text}
        onClick={() => {
          setMode(next);
        }}
      >
        <Icon />
      </IconButton>
    </Tooltip>
  );
}
