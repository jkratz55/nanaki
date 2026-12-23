import OpenInNew from '@mui/icons-material/OpenInNew';
import Button from '@mui/material/Button';
import type { InstanceDetail } from '@/api/generated';
import { EngineLabel } from '@/components/EngineLabel';
import { EnvironmentChip } from '@/components/EnvironmentChip';
import { ManagedBadge } from '@/components/ManagedBadge';
import { PageHeader } from '@/components/PageHeader';
import { StaleBadge } from '@/components/StaleBadge';
import { StatusChip } from '@/components/StatusChip';

interface InstanceHeaderProps {
  instance: InstanceDetail;
}

/** Says which instance the page is about and how it is. */
export function InstanceHeader({ instance }: InstanceHeaderProps) {
  const { name, engine, status, stale, cluster, environment, team, managed, links } = instance;
  return (
    <PageHeader
      title={name}
      breadcrumbs={[{ label: 'Instances', to: '/instances' }]}
      actions={
        links.grafana === null ? undefined : (
          <Button
            href={links.grafana}
            target="_blank"
            rel="noopener"
            startIcon={<OpenInNew />}
            variant="outlined"
          >
            Open in Grafana
          </Button>
        )
      }
    >
      <EngineLabel engine={engine} />
      <StatusChip status={status} />
      {stale && <StaleBadge disconnectedAt={cluster.disconnectedAt} />}
      {environment !== null && <EnvironmentChip environment={environment} />}
      {team !== null && <span>{team.name}</span>}
      {!managed && <ManagedBadge />}
    </PageHeader>
  );
}
