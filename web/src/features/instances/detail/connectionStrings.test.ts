import { describe, expect, it } from 'vitest';
import type { InstanceConnection } from '@/api/generated';
import { redisInstance } from '@/test/fixtures/instance';
import { cliCommand, urlTemplate } from './connectionStrings';

const endpoint = { host: 'orders.example.com', port: 6379 };

function withConnection(change: Partial<InstanceConnection>) {
  return { ...redisInstance, connection: { ...redisInstance.connection, ...change } };
}

describe('connectionStrings', () => {
  it.each<[string, Partial<InstanceConnection>, string, string]>([
    [
      'with TLS and its own CA',
      {},
      'redis-cli -h orders.example.com -p 6379 --tls --cacert orders-cache-ca.crt --askpass',
      'rediss://:<password>@orders.example.com:6379/0',
    ],
    [
      'with TLS and a public CA',
      { caPem: null },
      'redis-cli -h orders.example.com -p 6379 --tls --askpass',
      'rediss://:<password>@orders.example.com:6379/0',
    ],
    [
      'without TLS',
      { tls: false },
      'redis-cli -h orders.example.com -p 6379 --askpass',
      'redis://:<password>@orders.example.com:6379/0',
    ],
    [
      'without a password',
      { tls: false, authEnabled: false },
      'redis-cli -h orders.example.com -p 6379',
      'redis://orders.example.com:6379/0',
    ],
  ])('connects %s', (_, change, command, url) => {
    const instance = withConnection(change);
    expect(cliCommand(instance, endpoint)).toBe(command);
    expect(urlTemplate(instance, endpoint)).toBe(url);
  });
});
