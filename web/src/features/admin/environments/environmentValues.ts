import type { Environment, EnvironmentSettingsInput } from '@/api/generated';
import { splitList } from '@/lib/splitList';
import { formatLabels, parseLabels } from './labels';
import {
  defaultSettings,
  readSettings,
  type SettingsDocument,
  type Toleration,
} from './settingsDocument';

/** The numbers of an engine's settings are null while their field is empty. */
type Editable<T> = {
  [Key in keyof T]: T[Key] extends number | null ? number | null : T[Key];
};

/** The form has lists of numbers and names as text. */
type EngineValues<Engine extends 'redis' | 'dragonfly'> = Editable<
  Omit<SettingsDocument[Engine], 'allowedReplicas'>
> & { allowedReplicas: string };

/** What the form for the settings of an environment contains. */
export interface SettingsValues {
  production: boolean;
  mergePolicy: 'auto' | 'approval';
  networkPolicy: {
    enabled: boolean;
    monitoringNamespaces: string;
    monitoringPodSelector: string;
    nanakiNamespace: string;
    dragonflyOperatorNamespace: string;
  };
  hasTls: boolean;
  /** Kept while TLS is off, in case the user changes their mind. */
  tls: NonNullable<SettingsDocument['tls']>;
  hasKeyVault: boolean;
  keyVault: NonNullable<SettingsDocument['keyVault']>;
  scheduling: { nodeSelector: string; tolerations: TolerationValues[] };
  redis: EngineValues<'redis'>;
  dragonfly: EngineValues<'dragonfly'>;
}

/** What the form contains for one toleration. */
export interface TolerationValues {
  key: string;
  /** Equal or Exists. */
  operator: string;
  value: string;
  /** Empty for all of them. */
  effect: string;
  tolerationSeconds: number | null;
}

/** What the form for an environment contains. */
export interface EnvironmentValues {
  displayName: string;
  name: string;
  clusterId: string;
  active: boolean;
  sortOrder: number | null;
  settings: SettingsValues;
}

/** Returns what the form for a new environment begins with. */
export function newEnvironment(clusterId: string): EnvironmentValues {
  const { tls, keyVault, ...settings } = defaultSettings;
  return {
    displayName: '',
    name: '',
    clusterId,
    active: true,
    sortOrder: 0,
    settings: { ...toSettingsValues(settings), tls, keyVault },
  };
}

/** Returns what the form for an existing environment begins with. */
export function environmentValues(environment: Environment): EnvironmentValues {
  const { displayName, name, cluster, active, sortOrder, settings } = environment;
  return {
    displayName,
    name,
    clusterId: cluster.id,
    active,
    sortOrder,
    settings: toSettingsValues(readSettings(settings)),
  };
}

/** Translates the settings into what the form contains. */
export function toSettingsValues(document: SettingsDocument): SettingsValues {
  const { networkPolicy, tls, keyVault, scheduling, redis, dragonfly, ...general } = document;
  return {
    ...general,
    networkPolicy: {
      ...networkPolicy,
      monitoringNamespaces: networkPolicy.monitoringNamespaces.join(', '),
      monitoringPodSelector: formatLabels(networkPolicy.monitoringPodSelector),
    },
    hasTls: tls !== undefined,
    tls: tls ?? defaultSettings.tls,
    hasKeyVault: keyVault !== undefined,
    keyVault: keyVault ?? defaultSettings.keyVault,
    scheduling: {
      nodeSelector: formatLabels(scheduling.nodeSelector),
      tolerations: (scheduling.tolerations ?? []).map(toTolerationValues),
    },
    redis: { ...redis, allowedReplicas: redis.allowedReplicas.join(', ') },
    dragonfly: { ...dragonfly, allowedReplicas: dragonfly.allowedReplicas.join(', ') },
  };
}

function toTolerationValues(toleration: Toleration): TolerationValues {
  const { key = '', operator = 'Equal', value = '', effect = '' } = toleration;
  return { key, operator, value, effect, tolerationSeconds: toleration.tolerationSeconds ?? null };
}

/**
 * Translates the form into the document of SPEC §6.12. Only valid values result in one that the
 * Portal accepts. What is empty is left out, so that the default applies.
 */
export function toSettings(values: SettingsValues): EnvironmentSettingsInput {
  const { networkPolicy, hasTls, tls, hasKeyVault, keyVault, scheduling } = values;
  const podSelector = parseLabels(networkPolicy.monitoringPodSelector);
  const nodeSelector = parseLabels(scheduling.nodeSelector);
  const { cpuLimitMillis } = values.redis;
  return {
    production: values.production,
    mergePolicy: values.mergePolicy,
    networkPolicy: {
      enabled: networkPolicy.enabled,
      monitoringNamespaces: splitList(networkPolicy.monitoringNamespaces),
      ...(Object.keys(podSelector).length > 0 && { monitoringPodSelector: podSelector }),
      nanakiNamespace: networkPolicy.nanakiNamespace,
      dragonflyOperatorNamespace: networkPolicy.dragonflyOperatorNamespace,
    },
    ...(hasTls && { tls }),
    ...(hasKeyVault && { keyVault }),
    scheduling: {
      ...(Object.keys(nodeSelector).length > 0 && { nodeSelector }),
      ...(scheduling.tolerations.length > 0 && {
        tolerations: scheduling.tolerations.map(toToleration),
      }),
    },
    redis: { ...toEngine(values.redis), cpuLimitMillis },
    dragonfly: toEngine(values.dragonfly),
  };
}

function toEngine(values: EngineValues<'redis'> | EngineValues<'dragonfly'>) {
  const { allowedReplicas, ...rest } = values;
  return {
    ...Object.fromEntries(Object.entries(rest).filter(([, value]) => value !== null)),
    allowedReplicas: splitList(allowedReplicas).map(Number),
  };
}

function toToleration({
  key,
  operator,
  value,
  effect,
  tolerationSeconds,
}: TolerationValues): Toleration {
  return {
    ...(key !== '' && { key }),
    operator,
    ...(operator !== 'Exists' && { value }),
    ...(effect !== '' && { effect }),
    ...(effect === 'NoExecute' && tolerationSeconds !== null && { tolerationSeconds }),
  };
}
