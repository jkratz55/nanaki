import DnsOutlined from '@mui/icons-material/DnsOutlined';
import FactCheckOutlined from '@mui/icons-material/FactCheckOutlined';
import GroupsOutlined from '@mui/icons-material/GroupsOutlined';
import HistoryOutlined from '@mui/icons-material/HistoryOutlined';
import HubOutlined from '@mui/icons-material/HubOutlined';
import LayersOutlined from '@mui/icons-material/LayersOutlined';
import NewReleasesOutlined from '@mui/icons-material/NewReleasesOutlined';
import PaidOutlined from '@mui/icons-material/PaidOutlined';
import PersonOutlined from '@mui/icons-material/PersonOutlined';
import SourceOutlined from '@mui/icons-material/SourceOutlined';
import TuneOutlined from '@mui/icons-material/TuneOutlined';
import VerifiedOutlined from '@mui/icons-material/VerifiedOutlined';
import Box from '@mui/material/Box';
import Divider from '@mui/material/Divider';
import List from '@mui/material/List';
import ListSubheader from '@mui/material/ListSubheader';
import { NavigationItem } from './NavigationItem';
import { useSession } from './session/useSession';
import { useApprovalCount } from './useApprovalCount';

interface NavigationProps {
  /** Called when the user has chosen a page. */
  onNavigate?: () => void;
}

const administration = [
  { to: '/admin/clusters', label: 'Clusters', Icon: HubOutlined },
  { to: '/admin/environments', label: 'Environments', Icon: LayersOutlined },
  { to: '/admin/versions', label: 'Versions', Icon: NewReleasesOutlined },
  { to: '/admin/cost-centers', label: 'Cost centers', Icon: PaidOutlined },
  { to: '/admin/config-keys', label: 'Settings allowed', Icon: TuneOutlined },
  { to: '/admin/users', label: 'Users', Icon: PersonOutlined },
  { to: '/admin/audit', label: 'Audit log', Icon: HistoryOutlined },
  { to: '/admin/fleet-repo', label: 'Fleet repository', Icon: SourceOutlined },
  { to: '/admin/license', label: 'Dragonfly license', Icon: VerifiedOutlined },
];

/** The links to all pages that the user has access to. */
export function Navigation({ onNavigate }: NavigationProps) {
  const { user } = useSession();
  const approvals = useApprovalCount();
  return (
    <Box component="nav" aria-label="Main" onClick={onNavigate}>
      <List>
        <NavigationItem to="/instances" label="Instances" icon={<DnsOutlined />} />
        <NavigationItem
          to="/changes"
          label="Changes"
          icon={<FactCheckOutlined />}
          badge={{ count: approvals ?? 0, meaning: 'waiting for your approval' }}
        />
        <NavigationItem to="/teams" label="Teams" icon={<GroupsOutlined />} />
      </List>
      {user.isAdmin && (
        <>
          <Divider />
          <List subheader={<ListSubheader>Administration</ListSubheader>}>
            {administration.map(({ to, label, Icon }) => (
              <NavigationItem key={to} to={to} label={label} icon={<Icon />} />
            ))}
          </List>
        </>
      )}
    </Box>
  );
}
