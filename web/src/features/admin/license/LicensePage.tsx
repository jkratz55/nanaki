import Stack from '@mui/material/Stack';
import { useQuery } from '@tanstack/react-query';
import { getDragonflyLicense } from '@/api/generated';
import { queryKeys } from '@/api/queryKeys';
import { LoadingPage } from '@/components/LoadingPage';
import { PageHeader } from '@/components/PageHeader';
import { QueryBoundary } from '@/components/QueryBoundary';
import { LicensedInstancesCard } from './LicensedInstancesCard';
import { UsageCard } from './UsageCard';

/** Shows how much of what the license of Dragonfly allows is used (SPEC §15.7.6). */
export default function LicensePage() {
  const license = useQuery({
    queryKey: queryKeys.admin.license,
    queryFn: ({ signal }) => getDragonflyLicense({ signal }),
  });
  return (
    <>
      <PageHeader title="Dragonfly license" />
      <QueryBoundary query={license} skeleton={<LoadingPage />}>
        {(loaded) => (
          <Stack sx={{ gap: 2 }}>
            <UsageCard license={loaded} />
            <LicensedInstancesCard instances={loaded.instances} />
          </Stack>
        )}
      </QueryBoundary>
    </>
  );
}
