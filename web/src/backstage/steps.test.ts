import { describe, expect, it } from 'vitest';
import type { CallResult } from '../api/http';
import { buildSteps } from './steps';

function result(overrides: Partial<CallResult<unknown>>): CallResult<unknown> {
  return {
    service: 'donation',
    method: 'POST',
    path: '/donations',
    status: 201,
    ok: true,
    data: {},
    error: null,
    timings: [],
    durationMs: 18,
    requestId: 'req-1',
    replayed: false,
    unreachable: false,
    ...overrides,
  };
}

describe('buildSteps', () => {
  it('transforma o Server-Timing de uma doação na conversa completa', () => {
    const steps = buildSteps(
      result({
        timings: [
          { name: 'redis', desc: 'idempotency-miss', dur: 0.4 },
          { name: 'redis', desc: 'ngo-cache-miss', dur: 0.3 },
          { name: 'ngo', desc: 'http-200', dur: 4 },
          { name: 'postgres', desc: 'tx-donation-outbox', dur: 3 },
        ],
      }),
    );
    expect(steps.map((s) => s.path)).toEqual([
      ['browser', 'gateway', 'donation'],
      ['donation', 'redis'],
      ['donation', 'redis'],
      ['donation', 'ngo'],
      ['donation', 'postgres'],
      ['donation', 'gateway', 'browser'],
    ]);
    expect(steps[4].title).toContain('outbox');
    expect(steps[5]).toMatchObject({ kind: 'response', status: 'ok', title: '201 Created' });
  });

  it('marca fail-open como aviso', () => {
    const [, hop] = buildSteps(result({ timings: [{ name: 'ngo', desc: 'http-503', dur: 2 }] }));
    expect(hop).toMatchObject({ status: 'warn', path: ['donation', 'ngo'] });
    expect(hop.title).toContain('fail-open');
  });

  it('mostra o replay de idempotência na resposta', () => {
    const steps = buildSteps(result({ replayed: true, timings: [{ name: 'redis', desc: 'idempotency-hit', dur: 0.2 }] }));
    expect(steps.at(-1)?.title).toBe('201 Created · Idempotent-Replayed');
  });

  it('para no gateway quando o serviço está fora do ar', () => {
    const steps = buildSteps(result({ status: 502, ok: false, unreachable: true, error: { error: 'Serviço indisponível' } }));
    expect(steps).toHaveLength(2);
    expect(steps[0].path).toEqual(['browser', 'gateway']);
    expect(steps[1]).toMatchObject({ status: 'error', path: ['gateway', 'browser'] });
  });

  it('trata 4xx de regra de negócio como aviso, não erro', () => {
    const steps = buildSteps(result({ status: 422, ok: false, error: { error: 'Dados inválidos' } }));
    expect(steps.at(-1)).toMatchObject({ status: 'warn', detail: 'Dados inválidos' });
  });
});
