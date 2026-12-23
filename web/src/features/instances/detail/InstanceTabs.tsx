import { useId } from 'react';
import Box from '@mui/material/Box';
import Tab from '@mui/material/Tab';
import Tabs from '@mui/material/Tabs';
import { useSearchParams } from 'react-router';
import type { InstanceDetail } from '@/api/generated';
import { ActivityTab } from './tabs/ActivityTab';
import { ConfigurationTab } from './tabs/ConfigurationTab';
import { DiagnosticsTab } from './tabs/DiagnosticsTab';
import { MetricsTab } from './tabs/MetricsTab';
import { OverviewTab } from './tabs/OverviewTab';

interface InstanceTabsProps {
  instance: InstanceDetail;
}

const tabs = [
  { value: 'overview', label: 'Overview', Content: OverviewTab },
  { value: 'metrics', label: 'Metrics', Content: MetricsTab },
  { value: 'diagnostics', label: 'Diagnostics', Content: DiagnosticsTab },
  { value: 'configuration', label: 'Configuration', Content: ConfigurationTab },
  { value: 'activity', label: 'Activity', Content: ActivityTab },
] as const;

/** The parts of the detail page. The address names the one that is shown. */
export function InstanceTabs({ instance }: InstanceTabsProps) {
  const id = useId();
  const [params, setParams] = useSearchParams();
  const { value, Content } = tabs.find((tab) => tab.value === params.get('tab')) ?? tabs[0];
  return (
    <>
      <Tabs
        value={value}
        onChange={(_, tab: string) => {
          setParams({ tab }, { replace: true });
        }}
        aria-label="About this instance"
        variant="scrollable"
        sx={{ borderBottom: 1, borderColor: 'divider', mb: 2 }}
      >
        {tabs.map((tab) => (
          <Tab
            key={tab.value}
            value={tab.value}
            label={tab.label}
            id={`${id}-${tab.value}`}
            aria-controls={tab.value === value ? `${id}-panel` : undefined}
            sx={{ textTransform: 'none' }}
          />
        ))}
      </Tabs>
      <Box role="tabpanel" id={`${id}-panel`} aria-labelledby={`${id}-${value}`}>
        <Content instance={instance} />
      </Box>
    </>
  );
}
