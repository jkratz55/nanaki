import { useApprovalCount } from '@/app/useApprovalCount';
import { LoadingPage } from '@/components/LoadingPage';
import { PageHeader } from '@/components/PageHeader';
import { ChangesList } from './ChangesList';

/** Lists the change requests that the user may see (SPEC §15.7.4). */
export default function ChangeRequestsPage() {
  const approvals = useApprovalCount();
  return (
    <>
      <PageHeader title="Changes" />
      {approvals === undefined ? <LoadingPage /> : <ChangesList hasApprovals={approvals > 0} />}
    </>
  );
}
