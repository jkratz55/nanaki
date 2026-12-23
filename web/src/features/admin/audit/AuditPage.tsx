import { keepPreviousData, useQuery } from '@tanstack/react-query';
import { listAuditEntries } from '@/api/generated';
import { queryKeys } from '@/api/queryKeys';
import { LoadingPage } from '@/components/LoadingPage';
import { PageHeader } from '@/components/PageHeader';
import { QueryBoundary } from '@/components/QueryBoundary';
import { useAddress } from '@/lib/useAddress';
import { AuditFilters } from './AuditFilters';
import { AuditTable } from './AuditTable';
import { parseAuditView, toAuditQuery } from './auditView';

/** Shows who has done what (SPEC §15.7.6). */
export default function AuditPage() {
  const { params, update, setView } = useAddress();
  const view = parseAuditView(params);
  const query = toAuditQuery(view);
  const entries = useQuery({
    queryKey: queryKeys.admin.audit(query),
    queryFn: ({ signal }) => listAuditEntries({ query, signal }),
    placeholderData: keepPreviousData,
  });
  return (
    <>
      <PageHeader title="Audit log" />
      <AuditFilters view={view} onChange={update} />
      <QueryBoundary query={entries} skeleton={<LoadingPage />}>
        {({ items, total }) => (
          <AuditTable
            entries={items}
            total={total}
            view={view}
            onViewChange={setView}
            onChange={update}
          />
        )}
      </QueryBoundary>
    </>
  );
}
