import LockOutlined from '@mui/icons-material/LockOutlined';
import Box from '@mui/material/Box';
import Grid from '@mui/material/Grid';
import Link from '@mui/material/Link';
import Stack from '@mui/material/Stack';
import type { InstanceDetail } from '@/api/generated';
import { DetailCard } from '@/components/DetailCard';
import { EmptyState } from '@/components/EmptyState';
import { KeyValueGrid } from '@/components/KeyValueGrid';
import { EditButton } from '../../edit/EditButton';
import { describeSpec } from '../describeSpec';

interface ConfigurationTabProps {
  instance: InstanceDetail;
}

/** What the instance should be like, and where that is written down. */
export function ConfigurationTab({ instance }: ConfigurationTabProps) {
  const { desiredSpec, gitPath, links, cluster } = instance;
  if (desiredSpec === null) {
    return (
      <EmptyState
        icon={<LockOutlined />}
        title="This instance is read-only here"
        description={`Nanaki did not create it. Whoever installed it on ${cluster.name} has its definition${gitPath === null ? '' : `: ${gitPath}`}.`}
      />
    );
  }
  return (
    <Stack sx={{ gap: 2 }}>
      <Box>
        <EditButton instance={instance} />
      </Box>
      <Grid container spacing={2}>
        {describeSpec(desiredSpec, instance).map(({ title, items }) => (
          <Grid key={title} size={{ xs: 12, md: 6 }}>
            <DetailCard title={title}>
              <KeyValueGrid items={items} />
            </DetailCard>
          </Grid>
        ))}
        {gitPath !== null && (
          <Grid size={12}>
            <DetailCard title="Fleet repository">
              {links.gitFile === null ? (
                <code>{gitPath}</code>
              ) : (
                <Link href={links.gitFile} target="_blank" rel="noopener">
                  <code>{gitPath}</code>
                </Link>
              )}
            </DetailCard>
          </Grid>
        )}
      </Grid>
    </Stack>
  );
}
