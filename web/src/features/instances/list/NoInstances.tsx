import Add from '@mui/icons-material/Add';
import DnsOutlined from '@mui/icons-material/DnsOutlined';
import Button from '@mui/material/Button';
import { Link } from 'react-router';
import { EmptyState } from '@/components/EmptyState';
import { defaultView, isFiltered, type ListView } from './listView';

interface NoInstancesProps {
  view: ListView;
  onChange: (change: Partial<ListView>) => void;
}

/** Says why the list is empty, and what to do about it. */
export function NoInstances({ view, onChange }: NoInstancesProps) {
  const icon = <DnsOutlined />;
  if (isFiltered(view)) {
    const clear = () => {
      onChange(defaultView);
    };
    return (
      <EmptyState
        icon={icon}
        title="No instances match these filters"
        action={<Button onClick={clear}>Clear filters</Button>}
      />
    );
  }
  return (
    <EmptyState
      icon={icon}
      title="No instances yet"
      description="Provision the first Redis or Dragonfly instance of your team."
      action={
        <Button component={Link} to="/instances/new" variant="contained" startIcon={<Add />}>
          Provision
        </Button>
      }
    />
  );
}
