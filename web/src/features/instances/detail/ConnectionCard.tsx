import Download from '@mui/icons-material/Download';
import Button from '@mui/material/Button';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import type { InstanceDetail } from '@/api/generated';
import { CodeBlock } from '@/components/CodeBlock';
import { CopyField } from '@/components/CopyField';
import { DetailCard } from '@/components/DetailCard';
import { KeyValueGrid } from '@/components/KeyValueGrid';
import { downloadText } from '@/lib/downloadText';
import { formatDateTime } from '@/lib/time';
import { caFileName, cliCommand, formatEndpoint, urlTemplate } from './connectionStrings';

interface ConnectionCardProps {
  instance: InstanceDetail;
}

/** Tells developers how to connect to the instance. */
export function ConnectionCard({ instance }: ConnectionCardProps) {
  const { primary, readOnly, sentinel, tls, caPem, certificateNotAfter, keyVault } =
    instance.connection;
  if (primary === null && sentinel === null) {
    return (
      <DetailCard title="Connection">
        <Typography variant="body2" color="textSecondary">
          The addresses are known once the instance is in the cluster.
        </Typography>
      </DetailCard>
    );
  }
  const expiry =
    certificateNotAfter === null
      ? ''
      : `, the certificate is valid until ${formatDateTime(certificateNotAfter)}`;
  return (
    <DetailCard title="Connection">
      <Stack sx={{ gap: 2 }}>
        {primary !== null && <CopyField label="Primary" value={formatEndpoint(primary)} />}
        {readOnly !== null && <CopyField label="Read-only" value={formatEndpoint(readOnly)} />}
        {sentinel !== null && (
          <>
            <CopyField label="Sentinel" value={formatEndpoint(sentinel)} />
            <CopyField label="Master group" value={sentinel.masterGroup} />
          </>
        )}
        <KeyValueGrid
          items={[
            { label: 'Encryption', value: tls ? `TLS${expiry}` : 'None' },
            ...(keyVault.configured
              ? [
                  { label: 'Key Vault secret', value: keyVault.secretName },
                  {
                    label: 'Key Vault',
                    value: keyVault.synced
                      ? 'Up to date'
                      : `Not up to date. ${keyVault.message}`.trim(),
                  },
                ]
              : []),
          ]}
        />
        {caPem !== null && (
          <Button
            variant="outlined"
            startIcon={<Download />}
            onClick={() => {
              downloadText(caFileName(instance), caPem);
            }}
            sx={{ alignSelf: 'flex-start' }}
          >
            Download CA certificate
          </Button>
        )}
        {primary !== null && (
          <>
            <CodeBlock label="command" code={cliCommand(instance, primary)} />
            <CodeBlock label="URL" code={urlTemplate(instance, primary)} />
          </>
        )}
      </Stack>
    </DetailCard>
  );
}
