import type { Endpoint, InstanceDetail } from '@/api/generated';

/** The file name under which the CA certificate is downloaded. */
export function caFileName(instance: Pick<InstanceDetail, 'name'>): string {
  return `${instance.name}-ca.crt`;
}

/** Writes an endpoint as clients expect it. */
export function formatEndpoint({ host, port }: Endpoint): string {
  return `${host}:${port}`;
}

/**
 * Returns the command that connects to an instance. It asks for the password, which would
 * otherwise stay in the history of the shell.
 */
export function cliCommand(instance: InstanceDetail, { host, port }: Endpoint): string {
  const { tls, caPem, authEnabled } = instance.connection;
  return [
    `redis-cli -h ${host} -p ${port}`,
    ...(tls ? ['--tls'] : []),
    ...(tls && caPem !== null ? [`--cacert ${caFileName(instance)}`] : []),
    ...(authEnabled ? ['--askpass'] : []),
  ].join(' ');
}

/** Returns the URL that most client libraries accept, with a placeholder for the password. */
export function urlTemplate(instance: InstanceDetail, endpoint: Endpoint): string {
  const { tls, authEnabled } = instance.connection;
  const password = authEnabled ? ':<password>@' : '';
  return `${tls ? 'rediss' : 'redis'}://${password}${formatEndpoint(endpoint)}/0`;
}
