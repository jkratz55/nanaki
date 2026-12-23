import type { Engine } from '@/api/generated';

/** What the engines are called. */
export const engineNames: Record<Engine, string> = { redis: 'Redis', dragonfly: 'Dragonfly' };
