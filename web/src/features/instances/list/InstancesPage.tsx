import { PageHeader } from '@/components/PageHeader';
import { QueryBoundary } from '@/components/QueryBoundary';
import { useInstances } from '../hooks/useInstances';
import { InstanceFilters } from './InstanceFilters';
import { InstancesTable } from './InstancesTable';
import { NoInstances } from './NoInstances';
import { toQuery } from './listView';
import { useListView } from './useListView';

/** Lists the instances that the user may see (SPEC §15.7.1). */
export default function InstancesPage() {
  const [view, update] = useListView();
  const instances = useInstances(toQuery(view));
  const table = { view, onViewChange: update };
  return (
    <>
      <PageHeader title="Instances" />
      <InstanceFilters view={view} onChange={update} />
      <QueryBoundary
        query={instances}
        skeleton={<InstancesTable {...table} rows={[]} total={0} isLoading empty={null} />}
      >
        {({ items, total }) => (
          <InstancesTable
            {...table}
            rows={items}
            total={total}
            isLoading={instances.isPlaceholderData}
            empty={<NoInstances view={view} onChange={update} />}
          />
        )}
      </QueryBoundary>
    </>
  );
}
