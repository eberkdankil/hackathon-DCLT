import { describe, expect, it } from 'vitest';
import { parseServerTiming } from './serverTiming';

describe('parseServerTiming', () => {
  it('lê nome, desc e dur preservando a ordem', () => {
    const header = 'redis;desc="idempotency-miss";dur=0.42, ngo;desc="http-200";dur=4.1, postgres;desc="tx-donation-outbox";dur=3.10';
    expect(parseServerTiming(header)).toEqual([
      { name: 'redis', desc: 'idempotency-miss', dur: 0.42 },
      { name: 'ngo', desc: 'http-200', dur: 4.1 },
      { name: 'postgres', desc: 'tx-donation-outbox', dur: 3.1 },
    ]);
  });

  it('tolera header vazio, sem desc e dur inválido', () => {
    expect(parseServerTiming(null)).toEqual([]);
    expect(parseServerTiming('')).toEqual([]);
    expect(parseServerTiming('cache;dur=abc, db')).toEqual([
      { name: 'cache', desc: '', dur: null },
      { name: 'db', desc: '', dur: null },
    ]);
  });
});
