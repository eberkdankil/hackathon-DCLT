import { parseServerTiming, type TimingEntry } from './serverTiming';

export type ServiceId = 'ngo' | 'donation' | 'volunteer' | 'worker';

export interface ApiError {
  error: string;
  details?: Record<string, string>;
}

/** Resultado de uma chamada, com tudo que os bastidores precisam para contar a história. */
export interface CallResult<T> {
  service: ServiceId;
  method: string;
  path: string;
  status: number; // 0 = sem resposta (rede/timeout)
  ok: boolean;
  data: T | null;
  error: ApiError | null;
  timings: TimingEntry[];
  durationMs: number;
  requestId: string | null;
  replayed: boolean; // header Idempotent-Replayed
  unreachable: boolean; // gateway não alcançou o serviço (502) ou rede caiu
}

export interface CallOptions {
  body?: unknown;
  headers?: Record<string, string>;
  timeoutMs?: number;
}

function asApiError(json: unknown, status: number): ApiError {
  if (json && typeof json === 'object' && 'error' in json && typeof (json as ApiError).error === 'string') {
    return json as ApiError;
  }
  return { error: `HTTP ${status}` };
}

/** Chama um microsserviço através do gateway (/api/<serviço>/...). */
export async function call<T>(
  service: ServiceId,
  method: string,
  path: string,
  opts: CallOptions = {},
): Promise<CallResult<T>> {
  const started = performance.now();
  const controller = new AbortController();
  const timer = setTimeout(() => controller.abort(), opts.timeoutMs ?? 15000);
  const base = { service, method, path };

  try {
    const res = await fetch(`/api/${service}${path}`, {
      method,
      headers: {
        Accept: 'application/json',
        ...(opts.body !== undefined ? { 'Content-Type': 'application/json' } : {}),
        ...opts.headers,
      },
      body: opts.body !== undefined ? JSON.stringify(opts.body) : undefined,
      signal: controller.signal,
    });
    const text = await res.text();
    let json: unknown = null;
    try {
      json = text ? JSON.parse(text) : null;
    } catch {
      json = null;
    }
    return {
      ...base,
      status: res.status,
      ok: res.ok,
      data: res.ok ? (json as T) : null,
      error: res.ok ? null : asApiError(json, res.status),
      timings: parseServerTiming(res.headers.get('Server-Timing')),
      durationMs: performance.now() - started,
      requestId: res.headers.get('X-Request-ID'),
      replayed: res.headers.get('Idempotent-Replayed') === 'true',
      unreachable: res.headers.get('X-Gateway-Error') === 'upstream-unavailable',
    };
  } catch {
    return {
      ...base,
      status: 0,
      ok: false,
      data: null,
      error: { error: 'Sem conexão com o gateway' },
      timings: [],
      durationMs: performance.now() - started,
      requestId: null,
      replayed: false,
      unreachable: true,
    };
  } finally {
    clearTimeout(timer);
  }
}
