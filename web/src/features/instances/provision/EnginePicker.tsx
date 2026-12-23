import { useId } from 'react';
import Box from '@mui/material/Box';
import Grid from '@mui/material/Grid';
import Paper from '@mui/material/Paper';
import Radio from '@mui/material/Radio';
import RadioGroup from '@mui/material/RadioGroup';
import Typography from '@mui/material/Typography';
import type { Engine } from '@/api/generated';
import { EngineIcon } from '@/components/EngineIcon';
import { engineNames } from '@/components/engineNames';
import { FormSection } from '@/components/form/FormSection';

interface EnginePickerProps {
  value: Engine;
  onChange: (engine: Engine) => void;
}

const engines: { engine: Engine; description: string }[] = [
  {
    engine: 'redis',
    description: 'Sentinel high availability, primary on 6379, read replicas on 6380',
  },
  { engine: 'dragonfly', description: 'Multi-threaded, Redis-compatible' },
];

/** Chooses between the engines. */
export function EnginePicker({ value, onChange }: EnginePickerProps) {
  const id = useId();
  return (
    <FormSection title="Engine">
      <RadioGroup
        aria-label="Engine"
        value={value}
        onChange={(_, chosen) => {
          onChange(chosen === 'dragonfly' ? 'dragonfly' : 'redis');
        }}
      >
        <Grid container spacing={2}>
          {engines.map(({ engine, description }) => (
            <Grid key={engine} size={{ xs: 12, sm: 6 }}>
              <Paper
                component="label"
                variant="outlined"
                sx={{
                  display: 'flex',
                  alignItems: 'flex-start',
                  gap: 1.5,
                  p: 2,
                  height: '100%',
                  cursor: 'pointer',
                  borderColor: engine === value ? 'primary.main' : 'divider',
                }}
              >
                <EngineIcon engine={engine} />
                <Box sx={{ flex: 1 }}>
                  <Typography variant="subtitle2" component="span" id={`${id}-${engine}`}>
                    {engineNames[engine]}
                  </Typography>
                  <Typography variant="body2" color="textSecondary" id={`${id}-${engine}-text`}>
                    {description}
                  </Typography>
                </Box>
                <Radio
                  value={engine}
                  sx={{ p: 0 }}
                  slotProps={{
                    input: {
                      'aria-labelledby': `${id}-${engine}`,
                      'aria-describedby': `${id}-${engine}-text`,
                    },
                  }}
                />
              </Paper>
            </Grid>
          ))}
        </Grid>
      </RadioGroup>
    </FormSection>
  );
}
