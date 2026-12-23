import { z } from 'zod';
import type { EnvironmentSettings } from '@/api/generated';
import defaults from './defaultSettings.json';

const labels = z.record(z.string(), z.string());

const toleration = z.strictObject({
  key: z.string().optional(),
  // The Portal does not check these two either.
  operator: z.string().optional(),
  value: z.string().optional(),
  effect: z.string().optional(),
  tolerationSeconds: z.number().int().optional(),
});

/** Lets pods run on nodes that keep others away, in the words of Kubernetes. */
export type Toleration = z.infer<typeof toleration>;

const engine = {
  enabled: z.boolean(),
  namespace: z.string(),
  storageClassName: z.string(),
  minMemoryMb: z.number().int(),
  maxMemoryMb: z.number().int(),
  memoryStepMb: z.number().int(),
  allowedReplicas: z.array(z.number().int()),
  defaultReplicas: z.number().int(),
  grafanaUrlTemplate: z.string(),
};

/** The shape of the document of SPEC §6.12. Whether its values make sense is another matter. */
const shape = z.strictObject({
  production: z.boolean(),
  mergePolicy: z.enum(['auto', 'approval']),
  networkPolicy: z.strictObject({
    enabled: z.boolean(),
    monitoringNamespaces: z.array(z.string()),
    monitoringPodSelector: labels.optional(),
    nanakiNamespace: z.string(),
    dragonflyOperatorNamespace: z.string(),
  }),
  tls: z
    .strictObject({
      issuerKind: z.string(),
      issuerName: z.string(),
      issuerGroup: z.string(),
      duration: z.string(),
      renewBefore: z.string(),
      clusterDomain: z.string(),
    })
    .optional(),
  keyVault: z
    .strictObject({
      vaultUrl: z.string(),
      secretNamePrefix: z.string(),
      deletionPolicy: z.string(),
    })
    .optional(),
  scheduling: z.strictObject({
    nodeSelector: labels.optional(),
    tolerations: z.array(toleration).optional(),
  }),
  redis: z.strictObject({
    ...engine,
    storageFactor: z.number(),
    maxMemoryPercent: z.number().int(),
    cpuRequestMillis: z.number().int(),
    cpuLimitMillis: z.number().int().nullable(),
    proxyReplicas: z.number().int(),
  }),
  dragonfly: z.strictObject({
    ...engine,
    snapshotStorageFactor: z.number(),
    maxShards: z.number().int(),
    minMemoryPerShardMb: z.number().int(),
    tieringEnabled: z.boolean(),
    tieringStorageClassName: z.string(),
    maxTieringStorageGb: z.number().int(),
  }),
});

/** The settings of an environment, of which nothing but the optional sections is missing. */
export type SettingsDocument = z.infer<typeof shape>;

const complete = shape.required({ tls: true, keyVault: true });

/**
 * What applies to whatever a document leaves out. A test of the Portal compares it with what
 * the Portal does. `tls` and `keyVault` are off by default: theirs apply as soon as the
 * document has such a section.
 */
export const defaultSettings = complete.parse(defaults);

/** Reads the settings that the Portal has returned. */
export function readSettings(settings: EnvironmentSettings): SettingsDocument {
  return shape.parse(settings);
}

/** Reads a document that somebody has written. Says what is wrong if it cannot be read. */
export function parseSettings(
  text: string,
): { document: SettingsDocument; error: null } | { document: null; error: string } {
  let written: unknown;
  try {
    written = JSON.parse(text);
  } catch (cause) {
    const reason = cause instanceof Error ? `: ${cause.message}` : '';
    return { document: null, error: `This is not valid JSON${reason}` };
  }
  if (!isObject(written)) {
    return { document: null, error: 'The settings must be an object: { … }' };
  }
  const { tls, keyVault, ...rest } = defaultSettings;
  const base = {
    ...rest,
    ...(isObject(written['tls']) && { tls }),
    ...(isObject(written['keyVault']) && { keyVault }),
  };
  const { data, error } = shape.safeParse(merge(base, written));
  return data === undefined
    ? { document: null, error: describe(error) }
    : { document: data, error: null };
}

function isObject(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value);
}

/** Replaces values in the defaults, section by section. */
function merge(base: Record<string, unknown>, written: Record<string, unknown>) {
  const result = { ...base };
  for (const [key, value] of Object.entries(written)) {
    if (value === null && (key === 'tls' || key === 'keyVault')) {
      continue; // Another way to say that it is off.
    }
    const before = result[key];
    result[key] = isObject(before) && isObject(value) ? { ...before, ...value } : value;
  }
  return result;
}

function describe(error: z.ZodError): string {
  return error.issues
    .map(({ path, message }) => (path.length === 0 ? message : `${path.join('.')}: ${message}`))
    .join('\n');
}
