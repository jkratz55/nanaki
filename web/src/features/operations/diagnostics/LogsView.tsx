import DownloadOutlined from '@mui/icons-material/DownloadOutlined';
import Alert from '@mui/material/Alert';
import Button from '@mui/material/Button';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import type { LogsDiagnostic } from '@/api/generated';
import { CodeBlock } from '@/components/CodeBlock';
import { downloadText } from '@/lib/downloadText';
import { formatCount } from '@/lib/format';

/** The end of the log of a container. */
export function LogsView({ pod, container, lines, truncated }: LogsDiagnostic['data']) {
  const text = lines.join('\n');
  return (
    <Stack sx={{ gap: 2 }}>
      <Stack
        direction="row"
        sx={{ flexWrap: 'wrap', alignItems: 'center', justifyContent: 'space-between', gap: 1 }}
      >
        <Typography variant="body2">{`${formatCount(lines.length, 'line')} of ${container}`}</Typography>
        <Button
          size="small"
          startIcon={<DownloadOutlined />}
          disabled={lines.length === 0}
          onClick={() => {
            downloadText(`${pod}-${container}.log`, `${text}\n`);
          }}
        >
          Download
        </Button>
      </Stack>
      {truncated && <Alert severity="info">The log was too long. Only its end is shown.</Alert>}
      {lines.length > 0 && <CodeBlock label="log" code={text} />}
    </Stack>
  );
}
