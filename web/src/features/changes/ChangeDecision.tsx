import { ApprovalActions } from './ApprovalActions';
import { useChangeRequest } from './hooks/useChangeRequest';

interface ChangeDecisionProps {
  id: string;
}

/** The buttons with which an administrator decides about a change, for pages that only know its ID. */
export function ChangeDecision({ id }: ChangeDecisionProps) {
  const { data } = useChangeRequest(id);
  return data === undefined ? null : (
    <ApprovalActions change={data} actions={['approve', 'reject']} />
  );
}
