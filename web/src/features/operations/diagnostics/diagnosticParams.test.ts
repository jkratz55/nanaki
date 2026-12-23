import { describe, expect, it } from 'vitest';
import { defaultValues, isCount, toParams } from './diagnosticParams';

const everything = {
  pod: 'orders-cache-1',
  count: '10',
  event: ' fork ',
  container: ' sentinel ',
  tailLines: '1000',
  previous: true,
};

describe('toParams', () => {
  it('leaves out what does not matter for a diagnostic', () => {
    const pod = 'orders-cache-1';
    expect(toParams('info', everything)).toEqual({ diagnostic: 'info', pod });
    expect(toParams('ping', everything)).toEqual({ diagnostic: 'ping' });
    expect(toParams('slowlog', everything)).toEqual({ diagnostic: 'slowlog', pod, count: 10 });
    expect(toParams('latency', everything)).toEqual({ diagnostic: 'latency', pod, event: 'fork' });
    expect(toParams('logs', everything)).toEqual({
      diagnostic: 'logs',
      pod,
      container: 'sentinel',
      tailLines: 1000,
      previous: true,
    });
  });

  it('leaves out what the user has not chosen', () => {
    expect(toParams('latency', defaultValues)).toEqual({ diagnostic: 'latency' });
    expect(toParams('slowlog', defaultValues)).toEqual({ diagnostic: 'slowlog', count: 50 });
    expect(toParams('logs', { ...defaultValues, pod: 'orders-cache-0' })).toEqual({
      diagnostic: 'logs',
      pod: 'orders-cache-0',
      tailLines: 200,
    });
  });

  it('refuses what the Portal would refuse', () => {
    expect(toParams('logs', defaultValues)).toBeNull();
    expect(toParams('slowlog', { ...defaultValues, count: '129' })).toBeNull();
    expect(toParams('logs', { ...everything, tailLines: '1001' })).toBeNull();
    // Only what the diagnostic has can be wrong.
    expect(toParams('info', { ...everything, count: '', tailLines: '' })).not.toBeNull();
  });
});

describe('isCount', () => {
  it('accepts whole numbers from 1 to the limit', () => {
    const accepted = ['1', '128', '0', '129', '', ' ', '1.5', '-1', 'x'].filter((text) =>
      isCount(text, 128),
    );
    expect(accepted).toEqual(['1', '128']);
  });
});
