import { useState } from 'react';
import { useSearchParams } from 'react-router';
import { QueryBoundary } from '@/components/QueryBoundary';
import { ChangeFilters } from './ChangeFilters';
import { ChangesTable } from './ChangesTable';
import {
  formatChangesView,
  parseChangesView,
  toChangesQuery,
  type ChangesView,
} from './changesView';
import { useChangeRequests } from './hooks/useChangeRequests';
import { NoChanges } from './NoChanges';

interface ChangesListProps {
  /** Whether something is waiting for the user's approval. */
  hasApprovals: boolean;
}

/** The change requests, with what the user can filter them by. */
export function ChangesList({ hasApprovals }: ChangesListProps) {
  const [params, setParams] = useSearchParams();
  // Approving the last change must not make the list show something else.
  const [startsWithApprovals] = useState(hasApprovals);
  const view = parseChangesView(params, startsWithApprovals);
  const update = (change: Partial<ChangesView>) => {
    // The back button leads to the page before the list, not through every filter.
    setParams(formatChangesView({ ...view, page: 1, ...change }), { replace: true });
  };
  const changes = useChangeRequests(toChangesQuery(view));
  const table = { view, onViewChange: update };
  return (
    <>
      <ChangeFilters view={view} onChange={update} />
      <QueryBoundary
        query={changes}
        skeleton={<ChangesTable {...table} rows={[]} total={0} isLoading empty={null} />}
      >
        {({ items, total }) => (
          <ChangesTable
            {...table}
            rows={items}
            total={total}
            isLoading={changes.isPlaceholderData}
            empty={<NoChanges view={view} onChange={update} />}
          />
        )}
      </QueryBoundary>
    </>
  );
}
