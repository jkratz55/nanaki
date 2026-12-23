import Grid from '@mui/material/Grid';
import { ChoiceField } from '@/components/form/ChoiceField';
import { FormSection } from '@/components/form/FormSection';
import { SwitchField } from '@/components/form/SwitchField';
import { TextInput } from '@/components/form/TextInput';
import type { EnvironmentValues } from './environmentValues';
import { useSetting } from './useSetting';

/** Who issues the certificates of instances. */
export function TlsFields() {
  const hasTls = useSetting((settings) => settings.hasTls);
  const half = { xs: 12, sm: 6 };
  return (
    <FormSection title="TLS">
      <SwitchField<EnvironmentValues>
        name="settings.hasTls"
        label="Offer TLS"
        helperText="Needs cert-manager and an issuer in the cluster"
      />
      {hasTls && (
        <Grid container spacing={3}>
          <Grid size={half}>
            <TextInput<EnvironmentValues>
              name="settings.tls.issuerName"
              label="Issuer"
              isCode
              placeholder="internal-ca"
            />
          </Grid>
          <Grid size={half}>
            <ChoiceField<EnvironmentValues>
              name="settings.tls.issuerKind"
              label="Kind of issuer"
              choices={['ClusterIssuer', 'Issuer'].map((kind) => ({ value: kind, label: kind }))}
              helperText="An Issuer has to exist in the namespaces of the engines"
            />
          </Grid>
          <Grid size={half}>
            <TextInput<EnvironmentValues>
              name="settings.tls.issuerGroup"
              label="API group of the issuer"
              isCode
            />
          </Grid>
          <Grid size={half}>
            <TextInput<EnvironmentValues>
              name="settings.tls.clusterDomain"
              label="DNS domain of the cluster"
              isCode
              helperText="The same as clusterDomain of the Controller and the Agent"
            />
          </Grid>
          <Grid size={half}>
            <TextInput<EnvironmentValues>
              name="settings.tls.duration"
              label="Validity of certificates"
              isCode
              helperText="In hours, such as 8760h for a year"
            />
          </Grid>
          <Grid size={half}>
            <TextInput<EnvironmentValues>
              name="settings.tls.renewBefore"
              label="Renewed before they expire"
              isCode
              helperText="Such as 720h for 30 days"
            />
          </Grid>
        </Grid>
      )}
    </FormSection>
  );
}
