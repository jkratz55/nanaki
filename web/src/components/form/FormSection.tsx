import { useId, type ReactNode } from 'react';
import Paper from '@mui/material/Paper';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';

interface FormSectionProps {
  title: string;
  children: ReactNode;
}

/** Fields that belong together. */
export function FormSection({ title, children }: FormSectionProps) {
  const id = useId();
  return (
    <Paper component="section" variant="outlined" aria-labelledby={id} sx={{ p: 3 }}>
      <Typography id={id} component="h2" variant="subtitle1" sx={{ mb: 2 }}>
        {title}
      </Typography>
      <Stack sx={{ gap: 3 }}>{children}</Stack>
    </Paper>
  );
}
