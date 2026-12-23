import { useState } from 'react';
import { screen, waitFor } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { z } from 'zod';
import { ApiError } from '@/api/ApiError';
import { renderWithProviders } from '@/test/renderWithProviders';
import { FormDialog } from './FormDialog';
import { TextInput } from './TextInput';

const schema = z.object({
  name: z.string().refine((name) => name.trim() !== '', 'Enter a name'),
  notes: z.string(),
});

type Values = z.infer<typeof schema>;

interface ExampleProps {
  send: (values: Values) => Promise<string>;
  onSaved?: (result: string) => void;
  isEdit?: boolean;
}

function Example({ send, onSaved, isEdit = false }: ExampleProps) {
  const [isOpen, setIsOpen] = useState(true);
  return (
    <>
      <button
        onClick={() => {
          setIsOpen(true);
        }}
      >
        Open
      </button>
      <FormDialog
        isOpen={isOpen}
        onClose={() => {
          setIsOpen(false);
        }}
        title="Example"
        action="Save"
        schema={schema}
        initial={{ name: isEdit ? 'Before' : '', notes: '' }}
        isEdit={isEdit}
        send={send}
        {...(onSaved && { onSaved })}
      >
        <TextInput<Values> name="name" label="Name" />
        <TextInput<Values> name="notes" label="Notes" />
      </FormDialog>
    </>
  );
}

const refusal = (fields: { field: string; code: string; message: string }[]) =>
  new ApiError({
    status: 422,
    code: 'validation_failed',
    message: 'The request is invalid.',
    fields,
  });

describe('FormDialog', () => {
  it('sends the values without spaces around them, and closes', async () => {
    const send = vi.fn(() => Promise.resolve('done'));
    const onSaved = vi.fn();
    const { user } = renderWithProviders(<Example send={send} onSaved={onSaved} />);
    await user.type(await screen.findByRole('textbox', { name: 'Name' }), '  Ada ');
    await user.click(screen.getByRole('button', { name: 'Save' }));
    await waitFor(() => {
      expect(screen.queryByRole('dialog')).toBeNull();
    });
    expect(send).toHaveBeenCalledExactlyOnceWith({ name: 'Ada', notes: '' }, expect.anything());
    expect(onSaved).toHaveBeenCalledExactlyOnceWith('done');
  });

  it('says what is missing only when it was asked to send', async () => {
    const send = vi.fn(() => Promise.resolve(''));
    const { user } = renderWithProviders(<Example send={send} />);
    const name = await screen.findByRole('textbox', { name: 'Name' });
    expect(name).toBeValid();
    await user.click(screen.getByRole('button', { name: 'Save' }));
    expect(name).toHaveAccessibleDescription('Enter a name');
    expect(name).toBeInvalid();
    expect(send).not.toHaveBeenCalled();
  });

  it('shows what the Portal refuses at the field, until something changes', async () => {
    const send = vi.fn(() =>
      Promise.reject(
        refusal([
          { field: 'name', code: 'invalid', message: 'must be nicer' },
          { field: 'colour', code: 'invalid', message: 'is missing' },
        ]),
      ),
    );
    const { user } = renderWithProviders(<Example send={send} />);
    const name = await screen.findByRole('textbox', { name: 'Name' });
    await user.type(name, 'Ada');
    await user.click(screen.getByRole('button', { name: 'Save' }));
    await waitFor(() => {
      expect(name).toHaveAccessibleDescription('Must be nicer');
    });
    expect(screen.getByRole('alert')).toHaveTextContent('colour is missing');
    expect(screen.queryByText('The request is invalid.')).toBeNull();
    await user.type(name, '!');
    expect(name).toBeValid();
    expect(screen.queryByRole('alert')).toBeNull();
  });

  it('shows what is wrong with the request as a whole', async () => {
    const taken = new ApiError({ status: 409, code: 'name_taken', message: 'There is one.' });
    const { user } = renderWithProviders(<Example send={() => Promise.reject(taken)} />);
    await user.type(await screen.findByRole('textbox', { name: 'Name' }), 'Ada');
    await user.click(screen.getByRole('button', { name: 'Save' }));
    expect(await screen.findByRole('alert')).toHaveTextContent('There is one.');
    expect(screen.getByRole('button', { name: 'Save' })).toBeEnabled();
  });

  it('has nothing to save until something has changed', async () => {
    const { user } = renderWithProviders(<Example send={() => Promise.resolve('')} isEdit />);
    const name = await screen.findByRole('textbox', { name: 'Name' });
    expect(screen.getByRole('button', { name: 'Save' })).toBeDisabled();
    await user.type(name, '!');
    expect(screen.getByRole('button', { name: 'Save' })).toBeEnabled();
    await user.type(name, '{Backspace}');
    expect(screen.getByRole('button', { name: 'Save' })).toBeDisabled();
  });

  it('is closed only by its buttons, and begins again when it opens', async () => {
    const { user } = renderWithProviders(<Example send={() => Promise.resolve('')} />);
    await user.type(await screen.findByRole('textbox', { name: 'Name' }), 'Ada');
    await user.keyboard('{Escape}');
    expect(screen.getByRole('dialog')).toBeVisible();
    await user.click(screen.getByRole('button', { name: 'Cancel' }));
    await waitFor(() => {
      expect(screen.queryByRole('dialog')).toBeNull();
    });
    await user.click(screen.getByRole('button', { name: 'Open' }));
    expect(await screen.findByRole('textbox', { name: 'Name' })).toHaveValue('');
  });
});
