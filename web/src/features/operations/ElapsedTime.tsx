import { useEffect, useState } from 'react';
import { formatDuration } from '@/lib/time';

const tickMs = 1_000;

interface ElapsedTimeProps {
  from: string;
  /** Null as long as it goes on. */
  to: string | null;
}

/** How long something has taken so far, counting the seconds. */
export function ElapsedTime({ from, to }: ElapsedTimeProps) {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    if (to !== null) {
      return;
    }
    const timer = window.setInterval(() => {
      setNow(Date.now());
    }, tickMs);
    return () => {
      window.clearInterval(timer);
    };
  }, [to]);
  return <span>{formatDuration((to === null ? now : Date.parse(to)) - Date.parse(from))}</span>;
}
