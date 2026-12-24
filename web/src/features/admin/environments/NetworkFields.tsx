import Alert from '@mui/material/Alert';
import Grid from '@mui/material/Grid';
import { FormSection } from '@/components/form/FormSection';
import { SwitchField } from '@/components/form/SwitchField';
import { TextInput } from '@/components/form/TextInput';
import type { EnvironmentValues } from './environmentValues';
import { useSetting } from './useSetting';

/** Who may connect to the pods of instances directly. */
export function NetworkFields() {
  const isEnabled = useSetting(({ networkPolicy }) => networkPolicy.enabled);
  const opensAdminPort = useSetting(
    ({ networkPolicy, dragonfly }) =>
      dragonfly.enabled &&
      networkPolicy.monitoringNamespaces.trim() !== '' &&
      networkPolicy.monitoringPodSelector.trim() === '',
  );
  const half = { xs: 12, sm: 6 };
  return (
    <FormSection title="Network policy">
      <SwitchField<EnvironmentValues>
        name="settings.networkPolicy.enabled"
        label="Network policies"
        helperText="Only those who need to can connect to the pods of an instance"
      />
      {isEnabled ? (
        <>
          <Alert severity="info">
            They only work if the network plugin of the cluster enforces them, as Cilium and Calico
            do. Otherwise passwords and data can be read on their way between the pods of an
            instance, which do not encrypt them.
          </Alert>
          <Grid container spacing={3}>
            <Grid size={half}>
              <TextInput<EnvironmentValues>
                name="settings.networkPolicy.monitoringNamespaces"
                label="Monitoring namespaces"
                isCode
                helperText="May read the metrics. Separated by commas; empty means nobody."
              />
            </Grid>
            <Grid size={half}>
              <TextInput<EnvironmentValues>
                name="settings.networkPolicy.monitoringPodSelector"
                label="Monitoring pod labels"
                isCode
                isMultiline
                placeholder="app.kubernetes.io/name=prometheus"
                helperText="Only pods with these labels, one per line"
              />
            </Grid>
            <Grid size={half}>
              <TextInput<EnvironmentValues>
                name="settings.networkPolicy.nanakiNamespace"
                label="Namespace of Nanaki"
                isCode
                helperText="Where the Controller and the Agent run"
              />
            </Grid>
            <Grid size={half}>
              <TextInput<EnvironmentValues>
                name="settings.networkPolicy.dragonflyOperatorNamespace"
                label="Namespace of the Dragonfly operator"
                isCode
              />
            </Grid>
          </Grid>
          {opensAdminPort && (
            <Alert severity="warning">
              Dragonfly serves its metrics on its admin port, where anybody can run any command
              without a password. Enter the labels of your Prometheus, so that not every pod in the
              monitoring namespaces can connect to it.
            </Alert>
          )}
        </>
      ) : (
        <Alert severity="warning">
          Every pod in the cluster can connect to every port of the instances, including the admin
          port of Dragonfly, which asks for no password.
        </Alert>
      )}
    </FormSection>
  );
}
