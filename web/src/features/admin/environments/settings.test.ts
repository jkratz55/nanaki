import { describe, expect, it } from 'vitest';
import { defaultKeyVault, environment } from '@/test/fixtures/admin';
import { environmentSchema } from './environmentSchema';
import {
  environmentValues,
  newEnvironment,
  toSettings,
  toSettingsValues,
  type EnvironmentValues,
} from './environmentValues';
import { goDurationHours } from './goDuration';
import { findInvalidLabel, formatLabels, parseLabels } from './labels';
import { defaultSettings, parseSettings, readSettings } from './settingsDocument';

/** What the rules say about the settings of an environment after a change. */
function check(change: (values: EnvironmentValues) => void): Record<string, string> {
  const values = structuredClone(environmentValues(environment));
  change(values);
  const { error } = environmentSchema.safeParse(values);
  return Object.fromEntries(
    (error?.issues ?? []).map(({ path, message }) => [path.join('.'), message]),
  );
}

describe('settings', () => {
  it('survive the way into the form and back', () => {
    const document = readSettings({
      ...environment.settings,
      keyVault: { ...defaultKeyVault, vaultUrl: 'https://a.vault.azure.net' },
      scheduling: {
        nodeSelector: { pool: 'cache', 'example.com/fast': 'yes' },
        tolerations: [
          { key: 'cache', operator: 'Equal', value: 'only', effect: 'NoSchedule' },
          { operator: 'Exists', effect: 'NoExecute', tolerationSeconds: 60 },
        ],
      },
    });
    expect(toSettings(toSettingsValues(document))).toEqual(document);
  });

  it('do not say anything about what is off', () => {
    const settings = toSettings(newEnvironment('').settings);
    expect(settings).not.toHaveProperty('tls');
    expect(settings).not.toHaveProperty('keyVault');
    expect(settings).toEqual(parseSettings('{}').document);
  });

  it('of a new environment and of an existing one are valid', () => {
    const values = newEnvironment('01a2a330-0000-7000-8000-0000000000c2');
    const named = { ...values, name: 'test', displayName: 'Test' };
    expect(environmentSchema.safeParse(named).error?.issues).toBeUndefined();
    expect(check(() => undefined)).toEqual({});
  });
});

describe('parseSettings', () => {
  it('fills in defaults', () => {
    const { document, error } = parseSettings('{"production": true, "tls": {"issuerName": "ca"}}');
    expect(error).toBeNull();
    expect(document?.production).toBe(true);
    expect(document?.tls).toMatchObject({ issuerName: 'ca', issuerKind: 'ClusterIssuer' });
    expect(document?.keyVault).toBeUndefined();
    expect(document?.redis).toEqual(defaultSettings.redis);
  });

  it.each([
    ['{"production": }', /JSON/],
    ['[]', /./],
    ['{"produktion": true}', /produktion/],
    ['{"redis": {"minMemory": 1}}', /redis.*minMemory|minMemory/],
    ['{"redis": {"minMemoryMb": "1"}}', /redis\.minMemoryMb/],
  ])('refuses %s', (text, reason) => {
    const { document, error } = parseSettings(text);
    expect(document).toBeNull();
    expect(error).toMatch(reason);
  });

  it('takes null for a section that is off', () => {
    expect(parseSettings('{"tls": null}')).toMatchObject({ error: null });
    expect(parseSettings('{"tls": null}').document).not.toHaveProperty('tls');
  });
});

describe('environmentSchema', () => {
  it('compares the limits of memory', () => {
    const problems = check(({ settings }) => {
      settings.redis.maxMemoryMb = (settings.redis.minMemoryMb ?? 0) - 1;
    });
    expect(Object.keys(problems)).toEqual(['settings.redis.maxMemoryMb']);
  });

  it('wants the suggested number of pods to be possible', () => {
    const problems = check(({ settings }) => {
      settings.redis.defaultReplicas = 7;
      settings.redis.allowedReplicas = '3, 5';
    });
    expect(Object.keys(problems)).toEqual(['settings.redis.defaultReplicas']);
  });

  it('needs an odd number of Sentinels', () => {
    const problems = check(({ settings }) => {
      settings.redis.allowedReplicas = '3, 4';
    });
    expect(Object.keys(problems)).toEqual(['settings.redis.allowedReplicas']);
  });

  it('asks for an issuer and a vault only when they are used', () => {
    const forget = (values: EnvironmentValues) => {
      values.settings.tls.issuerName = '';
      values.settings.keyVault.vaultUrl = '';
    };
    expect(Object.keys(check(forget))).toEqual(['settings.tls.issuerName']);
    const problems = check((values) => {
      forget(values);
      values.settings.hasTls = false;
      values.settings.hasKeyVault = true;
    });
    expect(Object.keys(problems)).toEqual(['settings.keyVault.vaultUrl']);
  });

  it('checks tolerations one by one', () => {
    const problems = check(({ settings }) => {
      settings.scheduling.tolerations = [
        { key: 'a', operator: 'Equal', value: '', effect: '', tolerationSeconds: null },
        { key: '', operator: 'Equal', value: '', effect: '', tolerationSeconds: null },
      ];
    });
    expect(Object.keys(problems)).toEqual(['settings.scheduling.tolerations.1.key']);
  });
});

describe('labels', () => {
  it('are written one per line', () => {
    const labels = { a: 'b', 'example.com/c': '' };
    expect(formatLabels(labels)).toBe('a=b\nexample.com/c=');
    expect(parseLabels(' a=b \n\nexample.com/c=')).toEqual(labels);
  });

  it.each(['a', '=b', 'a=b c', '-a=b', 'a=b=c', 'Example.com/a=b'])('cannot be %j', (line) => {
    expect(findInvalidLabel(`fine=yes\n${line}`)).toBe(line);
  });

  it('may have a prefix and an empty value', () => {
    expect(findInvalidLabel('app.kubernetes.io/name=prometheus\nfast=')).toBeUndefined();
  });
});

it.each([
  ['8760h', 8760],
  ['1h30m', 1.5],
  ['90m', 1.5],
  ['0', null],
  ['30d', null],
  ['', null],
  ['-1h', null],
])('reads the duration %j', (text, hours) => {
  expect(goDurationHours(text)).toBe(hours);
});
