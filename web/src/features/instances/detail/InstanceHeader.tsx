import type { InstanceDetail } from '@/api/generated';
import { EngineLabel } from '@/components/EngineLabel';
import { EnvironmentChip } from '@/components/EnvironmentChip';
import { ManagedBadge } from '@/components/ManagedBadge';
import { PageHeader } from '@/components/PageHeader';
import { StaleBadge } from '@/components/StaleBadge';
import { StatusChip } from '@/components/StatusChip';
import { EditButton } from '../edit/EditButton';
import { InstanceMenu } from './InstanceMenu';

interface InstanceHeaderProps {
  instance: InstanceDetail;
}

/** Says which instance the page is about and how it is, with what can be done about it. */
export function InstanceHeader({ instance }: InstanceHeaderProps) {
  const { name, engine, status, stale, cluster, environment, team, managed } = instance;
  return (
    <PageHeader
      title={name}
      breadcrumbs={[{ label: 'Instances', to: '/instances' }]}
      actions={
        <>
          <EditButton instance={instance} />
          <InstanceMenu instance={instance} />
        </>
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
