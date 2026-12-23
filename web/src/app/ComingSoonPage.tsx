import ConstructionOutlined from '@mui/icons-material/ConstructionOutlined';
import { EmptyState } from '@/components/EmptyState';

/** Stands in for pages that later work packages add. */
export default function ComingSoonPage() {
  return (
    <EmptyState
      icon={<ConstructionOutlined />}
      title="This page is still being built"
      description="Until it is ready, use the API."
    />
  );
}
