import { AppShell } from './AppShell';
import { EventStreamProvider } from './events/EventStreamProvider';
import { SessionProvider } from './session/SessionProvider';

/** Everything that needs a signed-in user: all pages but /signed-out. */
export function SignedInApp() {
  return (
    <SessionProvider>
      <EventStreamProvider>
        <AppShell />
      </EventStreamProvider>
    </SessionProvider>
  );
}
