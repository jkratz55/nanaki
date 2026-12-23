import { useState } from 'react';
import Key from '@mui/icons-material/Key';
import Button from '@mui/material/Button';
import { z } from 'zod';
import { createClusterToken, type Cluster } from '@/api/generated';
import { queryKeys } from '@/api/queryKeys';
import { FormDialog } from '@/components/form/FormDialog';
import { TextInput } from '@/components/form/TextInput';
import { useAfterChange } from '@/components/useAfterChange';
import { requiredText } from '@/lib/fieldRules';
import { useDialog } from '@/lib/useDialog';
import { NewTokenDialog } from './NewTokenDialog';

interface CreateTokenProps {
  cluster: Cluster;
}

const maxDescriptionLength = 500;

const schema = z.object({
  description: requiredText(maxDescriptionLength, 'Say what the token is for'),
});

type TokenValues = z.infer<typeof schema>;

const initial: TokenValues = { description: '' };

/** Creates a token and shows it once. It exists nowhere but in the state of this component. */
export function CreateToken({ cluster: { id, displayName } }: CreateTokenProps) {
  const { isOpen, open, close } = useDialog();
  const [token, setToken] = useState<string | null>(null);
  const afterChange = useAfterChange();
  return (
    <>
      <Button
        startIcon={<Key />}
        sx={{ mt: 2 }}
        onClick={() => {
          open();
        }}
      >
        Create token
      </Button>
      <FormDialog
        isOpen={isOpen}
        onClose={close}
        title={`New token for ${displayName}`}
        action="Create token"
        schema={schema}
        initial={initial}
        send={async (body) => {
          // Returns nothing, because the mutation cache would keep the token.
          setToken((await createClusterToken({ path: { id }, body })).token);
        }}
        onSaved={() => {
          afterChange('Created the token', [queryKeys.clusters.tokens(id)]);
        }}
      >
        <TextInput<TokenValues>
          name="description"
          label="Description"
          helperText="Such as who uses it and since when. Cannot be changed later."
          hasFocus
        />
      </FormDialog>
      {token !== null && (
        <NewTokenDialog
          token={token}
          onClose={() => {
            setToken(null);
          }}
        />
      )}
    </>
  );
}
