import Grid from '@mui/material/Grid';
import { ChoiceField } from '@/components/form/ChoiceField';
import { FormSection } from '@/components/form/FormSection';
import { SwitchField } from '@/components/form/SwitchField';
import { TextInput } from '@/components/form/TextInput';
import type { EnvironmentValues } from './environmentValues';
import { useSetting } from './useSetting';

/** Where the passwords of instances are published. */
export function KeyVaultFields() {
  const hasKeyVault = useSetting((settings) => settings.hasKeyVault);
  const half = { xs: 12, sm: 6 };
  return (
    <FormSection title="Key Vault">
      <SwitchField<EnvironmentValues>
        name="settings.hasKeyVault"
        label="Publish passwords in an Azure Key Vault"
        helperText="The Controller in the cluster has to be allowed to write secrets there"
      />
      {hasKeyVault && (
        <Grid container spacing={3}>
          <Grid size={12}>
            <TextInput<EnvironmentValues>
              name="settings.keyVault.vaultUrl"
              label="Address of the vault"
              isCode
              placeholder="https://my-vault.vault.azure.net"
            />
          </Grid>
          <Grid size={half}>
            <TextInput<EnvironmentValues>
              name="settings.keyVault.secretNamePrefix"
              label="Prefix of the secrets"
              isCode
              helperText="In front of the name of the instance"
            />
          </Grid>
          <Grid size={half}>
            <ChoiceField<EnvironmentValues>
              name="settings.keyVault.deletionPolicy"
              label="When an instance is deleted"
              choices={[
                { value: 'Delete', label: 'Delete its secret' },
                { value: 'Retain', label: 'Keep its secret' },
              ]}
            />
          </Grid>
        </Grid>
      )}
    </FormSection>
  );
}
