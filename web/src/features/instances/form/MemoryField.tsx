import Box from '@mui/material/Box';
import Slider from '@mui/material/Slider';
import Stack from '@mui/material/Stack';
import type { EngineLimits } from '@/api/generated';
import { NumberField } from '@/components/form/NumberField';
import { formatMemory } from '@/lib/format';
import { memoryRange, usualMemorySizes } from './formCatalog';
import type { InstanceValues } from './instanceValues';
import { useInstanceField } from './useInstanceField';

interface MemoryFieldProps {
  /** Undefined as long as no environment is chosen. */
  limits: EngineLimits | undefined;
}

/** How much memory each pod gets: a usual amount with the slider, any other with the number. */
export function MemoryField({ limits }: MemoryFieldProps) {
  const { field } = useInstanceField('memoryMb');
  if (limits === undefined) {
    return (
      <NumberField<InstanceValues>
        name="memoryMb"
        label="Memory per pod"
        unit="MiB"
        helperText="Choose an environment to see what is possible"
      />
    );
  }
  const { min, max } = memoryRange(limits);
  const step = limits.memoryStepMb;
  // Spread evenly. By amount, all but the largest would be next to each other.
  const sizes = usualMemorySizes(limits);
  const last = sizes.length - 1;
  const value = field.value ?? min;
  const position = sizes.findLastIndex((size) => size <= value);
  const textAt = (index: number) => formatMemory(sizes[index] ?? min);
  return (
    <Stack direction="row" sx={{ gap: 5, alignItems: 'flex-start' }}>
      <Box sx={{ flex: 1, pl: 2, pt: 0.5 }}>
        <Slider
          aria-label="Usual amounts of memory"
          value={Math.max(position, 0)}
          onChange={(_, index) => {
            field.onChange(sizes[index]);
          }}
          onChangeCommitted={field.onBlur}
          min={0}
          max={last}
          step={1}
          getAriaValueText={textAt}
          valueLabelDisplay="auto"
          valueLabelFormat={textAt}
          marks={sizes.map((_, index) =>
            index === 0 || index === last
              ? { value: index, label: textAt(index) }
              : { value: index },
          )}
        />
      </Box>
      <Box sx={{ width: (theme) => theme.spacing(26) }}>
        <NumberField<InstanceValues>
          name="memoryMb"
          label="Memory per pod"
          unit="MiB"
          min={min}
          max={max}
          step={step}
          helperText={`${formatMemory(value)}, in steps of ${formatMemory(step)}`}
        />
      </Box>
    </Stack>
  );
}
