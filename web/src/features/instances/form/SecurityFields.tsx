import Typography from '@mui/material/Typography';
import { FormSection } from '@/components/form/FormSection';
import { SwitchField } from '@/components/form/SwitchField';
import { useInstanceForm } from './InstanceFormContext';
import type { InstanceValues } from './instanceValues';

/** How the instance is protected. */
export function SecurityFields() {
  const { environment, before, derived } = useInstanceForm();
  const isAvailable = environment?.tlsAvailable !== false || before?.tls === true;
  const secret = derived?.keyVaultSecretName ?? null;
  return (
    <FormSection title="Security">
      <SwitchField<InstanceValues>
        name="tls"
        label="TLS"
        isDisabled={!isAvailable}
        helperText={
          isAvailable
            ? 'Encrypts connections. Clients need the CA certificate, which the instance’s page offers.'
            : 'Not available: this environment has no certificate issuer'
        }
      />
      {before === undefined && (
        <Typography variant="body2" color="textSecondary">
          A password is generated automatically
          {secret === null ? (
            '.'
          ) : (
            <>
              {' and published to Azure Key Vault as '}
              <code>{secret}</code>.
            </>
          )}
        </Typography>
      )}
    </FormSection>
  );
}
