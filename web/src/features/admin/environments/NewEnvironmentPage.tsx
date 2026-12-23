import { useState } from 'react';
import { useNavigate, useSearchParams } from 'react-router';
import { PageHeader } from '@/components/PageHeader';
import { parseId } from '@/lib/addressParams';
import { EnvironmentForm } from './EnvironmentForm';
import { newEnvironment } from './environmentValues';

/** Makes a cluster available for provisioning (SPEC §15.7.6). */
export default function NewEnvironmentPage() {
  const [params] = useSearchParams();
  const navigate = useNavigate();
  const [initial] = useState(() => newEnvironment(parseId(params.get('cluster')) ?? ''));
  return (
    <>
      <PageHeader
        title="New environment"
        breadcrumbs={[{ label: 'Environments', to: '/admin/environments' }]}
      />
      <EnvironmentForm
        initial={initial}
        onSaved={({ id }) => {
          void navigate(`/admin/environments/${id}`);
        }}
      />
    </>
  );
}
