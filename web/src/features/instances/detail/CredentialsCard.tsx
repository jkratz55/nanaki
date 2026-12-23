import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import { revealInstanceCredentials, type InstanceDetail } from '@/api/generated';
import { DetailCard } from '@/components/DetailCard';
import { KeyValueGrid } from '@/components/KeyValueGrid';
import { RelativeTime } from '@/components/RelativeTime';
import { SecretField } from '@/components/SecretField';

interface CredentialsCardProps {
  instance: InstanceDetail;
}

/** Shows the password to those who may see it, and only when they ask for it. */
export function CredentialsCard({ instance }: CredentialsCardProps) {
  const { id, managed, observedAt, connection, credentials, permissions } = instance;
  const reveal = async () => {
    const { password } = await revealInstanceCredentials({ path: { id } });
    return password;
  };
  return (
    <DetailCard title="Credentials">
      <Stack sx={{ gap: 2 }}>
        {permissions.revealCredentials ? (
          <>
            <SecretField label="Password" reveal={reveal} />
            <Typography variant="caption" color="textSecondary">
              Reveals are recorded in the audit log.
            </Typography>
          </>
        ) : (
          <Typography variant="body2" color="textSecondary">
            {observedAt !== null && !connection.authEnabled
              ? 'This instance does not ask for a password.'
              : 'The password cannot be shown in the current state of the instance.'}
          </Typography>
        )}
        {managed && credentials.passwordVersion > 0 && (
          <KeyValueGrid
            items={[
              { label: 'Password version', value: credentials.passwordVersion },
              {
                label: 'Last rotation',
                value:
                  credentials.lastRotatedAt === null ? (
                    'Never'
                  ) : (
                    <RelativeTime at={credentials.lastRotatedAt} />
                  ),
              },
            ]}
          />
        )}
      </Stack>
    </DetailCard>
  );
}
