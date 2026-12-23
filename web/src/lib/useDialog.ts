import { useCallback, useState } from 'react';

/**
 * Whether a dialog is open, and what it is about. That stays until the dialog opens again,
 * because a closing dialog is still visible for a moment.
 */
export function useDialog<T = undefined>() {
  const [isOpen, setIsOpen] = useState(false);
  const [target, setTarget] = useState<T | undefined>();
  const open = useCallback((about?: T) => {
    setTarget(() => about);
    setIsOpen(true);
  }, []);
  const close = useCallback(() => {
    setIsOpen(false);
  }, []);
  return { isOpen, target, open, close };
}
