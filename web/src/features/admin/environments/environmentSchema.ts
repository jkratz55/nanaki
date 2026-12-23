import { z } from 'zod';
import { displayName, slug } from '@/lib/fieldRules';
import { splitList } from '@/lib/splitList';
import type { EnvironmentValues, SettingsValues } from './environmentValues';
import { goDurationHours } from './goDuration';
import { findInvalidLabel } from './labels';

const maxSortOrder = 2 ** 31 - 1;
const namespacePattern = /^[a-z\d]([a-z\d-]{0,61}[a-z\d])?$/;
const domainPattern = /^[a-z\d]([a-z\d-]*[a-z\d])?(\.[a-z\d]([a-z\d-]*[a-z\d])?)*$/;
const vaultPattern = /^https:\/\/[a-zA-Z\d-]{3,24}\.vault\.[a-z.]+\/?$/;
const secretPrefixPattern = /^[a-zA-Z][\da-zA-Z-]{0,86}$/;

const count = z.number().int('Must be a whole number').nullable();
const factor = z.number().nullable();

const engine = {
  enabled: z.boolean(),
  namespace: z.string(),
  storageClassName: z.string(),
  minMemoryMb: count,
  maxMemoryMb: count,
  memoryStepMb: count,
  allowedReplicas: z.string(),
  defaultReplicas: count,
  grafanaUrlTemplate: z.string(),
};

const settingsShape = z.object({
  production: z.boolean(),
  mergePolicy: z.enum(['auto', 'approval']),
  networkPolicy: z.object({
    enabled: z.boolean(),
    monitoringNamespaces: z.string(),
    monitoringPodSelector: z.string(),
    nanakiNamespace: z.string(),
    dragonflyOperatorNamespace: z.string(),
  }),
  hasTls: z.boolean(),
  tls: z.object({
    issuerKind: z.string(),
    issuerName: z.string(),
    issuerGroup: z.string(),
    duration: z.string(),
    renewBefore: z.string(),
    clusterDomain: z.string(),
  }),
  hasKeyVault: z.boolean(),
  keyVault: z.object({
    vaultUrl: z.string(),
    secretNamePrefix: z.string(),
    deletionPolicy: z.string(),
  }),
  scheduling: z.object({
    nodeSelector: z.string(),
    tolerations: z.array(
      z.object({
        key: z.string(),
        operator: z.string(),
        value: z.string(),
        effect: z.string(),
        tolerationSeconds: count,
      }),
    ),
  }),
  redis: z.object({
    ...engine,
    storageFactor: factor,
    maxMemoryPercent: count,
    cpuRequestMillis: count,
    cpuLimitMillis: count,
    proxyReplicas: count,
  }),
  dragonfly: z.object({
    ...engine,
    snapshotStorageFactor: factor,
    maxShards: count,
    minMemoryPerShardMb: count,
    tieringEnabled: z.boolean(),
    tieringStorageClassName: z.string(),
    maxTieringStorageGb: count,
  }),
}) satisfies z.ZodType<SettingsValues>;

/** Reports a problem with a setting unless a condition is met. */
type Ensure = (isFine: boolean, setting: string, message: string) => void;

/**
 * The rules for environments. Those for the settings mirror the ones of the Portal (SPEC §6.12),
 * which has the last word.
 */
export const environmentSchema = z.object({
  displayName: displayName(),
  name: slug('Enter an identifier'),
  clusterId: z.string().min(1, 'Choose a cluster'),
  active: z.boolean(),
  sortOrder: count.refine(
    (value) => value !== null && Math.abs(value) <= maxSortOrder,
    'Enter a whole number',
  ),
  settings: settingsShape.superRefine((settings, context) => {
    const ensure: Ensure = (isFine, setting, message) => {
      if (!isFine) {
        context.addIssue({ code: 'custom', path: setting.split('.'), message });
      }
    };
    checkNetwork(settings, ensure);
    checkTls(settings, ensure);
    checkKeyVault(settings, ensure);
    checkScheduling(settings, ensure);
    checkEngine(settings, 'redis', ensure);
    checkEngine(settings, 'dragonfly', ensure);
    checkRedis(settings.redis, ensure);
    checkDragonfly(settings.dragonfly, ensure);
    ensure(
      settings.redis.namespace.trim() !== settings.dragonfly.namespace.trim(),
      'dragonfly.namespace',
      'Must differ from the namespace for Redis',
    );
  }),
}) satisfies z.ZodType<EnvironmentValues>;

const notANamespace = 'Must be the name of a namespace';

function isNamespace(name: string): boolean {
  return namespacePattern.test(name.trim());
}

function checkNetwork({ networkPolicy }: SettingsValues, ensure: Ensure): void {
  if (!networkPolicy.enabled) {
    return;
  }
  const wrong = splitList(networkPolicy.monitoringNamespaces).find((name) => !isNamespace(name));
  ensure(
    wrong === undefined,
    'networkPolicy.monitoringNamespaces',
    `${wrong ?? ''} is not the name of a namespace`,
  );
  checkLabels(networkPolicy.monitoringPodSelector, 'networkPolicy.monitoringPodSelector', ensure);
  for (const field of ['nanakiNamespace', 'dragonflyOperatorNamespace'] as const) {
    ensure(isNamespace(networkPolicy[field]), `networkPolicy.${field}`, notANamespace);
  }
}

function checkLabels(text: string, setting: string, ensure: Ensure): void {
  const wrong = findInvalidLabel(text);
  ensure(wrong === undefined, setting, `${wrong ?? ''} is not a label such as app=prometheus`);
}

function checkTls({ hasTls, tls }: SettingsValues, ensure: Ensure): void {
  if (!hasTls) {
    return;
  }
  ensure(tls.issuerName.trim() !== '', 'tls.issuerName', 'Enter the name of the issuer');
  ensure(tls.issuerGroup.trim() !== '', 'tls.issuerGroup', 'Enter the group of the issuer');
  const duration = goDurationHours(tls.duration);
  const renewBefore = goDurationHours(tls.renewBefore);
  ensure(duration !== null && duration >= 1, 'tls.duration', 'Must be at least 1h, such as 8760h');
  ensure(renewBefore !== null && renewBefore > 0, 'tls.renewBefore', 'Must be like 720h');
  if (duration !== null && renewBefore !== null) {
    ensure(renewBefore < duration, 'tls.renewBefore', 'Must be shorter than the validity');
  }
  ensure(
    domainPattern.test(tls.clusterDomain.trim()),
    'tls.clusterDomain',
    'Must be a DNS name such as cluster.local',
  );
}

function checkKeyVault({ hasKeyVault, keyVault }: SettingsValues, ensure: Ensure): void {
  if (!hasKeyVault) {
    return;
  }
  ensure(
    vaultPattern.test(keyVault.vaultUrl.trim()),
    'keyVault.vaultUrl',
    'Must be like https://my-vault.vault.azure.net',
  );
  ensure(
    secretPrefixPattern.test(keyVault.secretNamePrefix.trim()),
    'keyVault.secretNamePrefix',
    'At most 87 letters, digits and hyphens, beginning with a letter',
  );
}

function checkScheduling({ scheduling }: SettingsValues, ensure: Ensure): void {
  checkLabels(scheduling.nodeSelector, 'scheduling.nodeSelector', ensure);
  for (const [index, { key, operator }] of scheduling.tolerations.entries()) {
    ensure(
      operator === 'Equal' || operator === 'Exists',
      `scheduling.tolerations.${index}.operator`,
      'Choose one',
    );
    ensure(
      key.trim() !== '' || operator === 'Exists',
      `scheduling.tolerations.${index}.key`,
      'Enter the key of the taint',
    );
  }
}

function checkEngine(
  settings: SettingsValues,
  engineName: 'redis' | 'dragonfly',
  ensure: Ensure,
): void {
  const values = settings[engineName];
  const setting = (name: keyof typeof engine) => `${engineName}.${name}`;
  // Checked even if the engine is off: existing instances still live there.
  ensure(isNamespace(values.namespace), setting('namespace'), notANamespace);
  if (!values.enabled) {
    return;
  }
  const { minMemoryMb: min, maxMemoryMb: max, memoryStepMb: step, defaultReplicas } = values;
  const replicas = splitList(values.allowedReplicas).map(Number);
  ensure(values.storageClassName.trim() !== '', setting('storageClassName'), 'Enter a class');
  ensure(step !== null && step > 0, setting('memoryStepMb'), 'Must be more than 0');
  ensure(min !== null && min > 0, setting('minMemoryMb'), 'Must be more than 0');
  ensure(
    max !== null && max >= (min ?? 0),
    setting('maxMemoryMb'),
    'Must not be less than the minimum',
  );
  ensure(
    replicas.length > 0 && replicas.every(isPossible[engineName].test),
    setting('allowedReplicas'),
    isPossible[engineName].message,
  );
  ensure(
    defaultReplicas !== null && replicas.includes(defaultReplicas),
    setting('defaultReplicas'),
    'Must be one of the possible numbers',
  );
  ensure(
    values.grafanaUrlTemplate.trim() === '' || isWebAddress(values.grafanaUrlTemplate),
    setting('grafanaUrlTemplate'),
    'Must be an address that begins with https:// or http://',
  );
}

const isPossible = {
  redis: {
    test: (pods: number) => pods === 3 || pods === 5 || pods === 7,
    message: 'Only 3, 5 and 7 are possible, because Sentinel needs a majority',
  },
  dragonfly: {
    test: (pods: number) => Number.isInteger(pods) && pods >= 1,
    message: 'Must be whole numbers from 1, such as 1, 2, 3',
  },
};

function isWebAddress(template: string): boolean {
  const address = URL.parse(template.trim().replaceAll(/\{\{(namespace|name)\}\}/g, 'n'));
  return address !== null && ['https:', 'http:'].includes(address.protocol);
}

function checkRedis(redis: SettingsValues['redis'], ensure: Ensure): void {
  if (!redis.enabled) {
    return;
  }
  const { storageFactor, maxMemoryPercent: percent, cpuRequestMillis, cpuLimitMillis } = redis;
  ensure(storageFactor !== null && storageFactor > 0, 'redis.storageFactor', 'Must be more than 0');
  ensure(
    percent !== null && percent >= 10 && percent <= 95,
    'redis.maxMemoryPercent',
    'Must be between 10 and 95',
  );
  ensure(
    cpuRequestMillis !== null && cpuRequestMillis > 0,
    'redis.cpuRequestMillis',
    'Must be more than 0',
  );
  ensure(
    cpuLimitMillis === null || cpuLimitMillis >= (cpuRequestMillis ?? 0),
    'redis.cpuLimitMillis',
    'Must not be less than the request',
  );
  ensure(
    redis.proxyReplicas !== null && redis.proxyReplicas >= 2,
    'redis.proxyReplicas',
    'Must be at least 2',
  );
}

function checkDragonfly(dragonfly: SettingsValues['dragonfly'], ensure: Ensure): void {
  if (!dragonfly.enabled) {
    return;
  }
  const { snapshotStorageFactor, maxShards, minMemoryPerShardMb, maxTieringStorageGb } = dragonfly;
  ensure(
    snapshotStorageFactor !== null && snapshotStorageFactor >= 1.2,
    'dragonfly.snapshotStorageFactor',
    'Must be at least 1.2',
  );
  ensure(maxShards !== null && maxShards >= 1, 'dragonfly.maxShards', 'Must be at least 1');
  ensure(
    minMemoryPerShardMb !== null && minMemoryPerShardMb >= 0,
    'dragonfly.minMemoryPerShardMb',
    'Must not be negative',
  );
  if (dragonfly.tieringEnabled) {
    ensure(
      dragonfly.tieringStorageClassName.trim() !== '',
      'dragonfly.tieringStorageClassName',
      'Enter a class',
    );
    ensure(
      maxTieringStorageGb !== null && maxTieringStorageGb >= 1,
      'dragonfly.maxTieringStorageGb',
      'Must be at least 1',
    );
  }
}
