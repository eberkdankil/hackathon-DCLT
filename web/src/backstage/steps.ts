import type { CallResult } from '../api/http';
import type { TimingEntry } from '../api/serverTiming';
import { NODES, type NodeId } from './catalog';

export type StepStatus = 'ok' | 'warn' | 'error' | 'info';
export type StepKind = 'request' | 'hop' | 'response' | 'async';

/** Um salto da conversa: um caminho no diagrama + a explicação do que aconteceu. */
export interface StepInput {
  kind: StepKind;
  path: NodeId[];
  title: string;
  detail?: string;
  explain?: string; // "por que isso importa"
  status: StepStatus;
  durationMs?: number | null;
  offsetLabel?: string;
}

interface HopText {
  title: string;
  explain?: string;
  status?: StepStatus;
}

/** Códigos enviados pelos serviços no Server-Timing (`nome:desc`) -> narrativa. */
const HOPS: Record<string, HopText> = {
  // donation-service: idempotência
  'redis:idempotency-miss': {
    title: 'Idempotency-Key nova: primeira vez que vemos este pedido',
    explain: 'Cada pedido de doação leva uma chave única. Guardamos a resposta por 24h para que um clique duplo nunca vire duas doações.',
  },
  'redis:idempotency-hit': {
    title: 'Pedido repetido encontrado no Redis: devolvemos a doação original',
    explain: 'Mesma Idempotency-Key = mesmo pedido. Nada é gravado de novo.',
  },
  'redis:idempotency-error': {
    title: 'Redis indisponível: a idempotência fica garantida pelo banco',
    explain: 'O Redis é só o caminho rápido. Um índice único no PostgreSQL impede duplicidade mesmo sem ele.',
    status: 'warn',
  },
  'redis:idempotency-store': { title: 'Resposta guardada para futuras repetições (24h)' },

  // donation-service: validação da ONG
  'redis:ngo-cache-hit': {
    title: 'ONG validada recentemente: confirmada pelo cache',
    explain: 'Evita perguntar ao ngo-service em toda doação. O hot path fica mais rápido e menos acoplado.',
  },
  'redis:ngo-cache-miss': { title: 'ONG não está em cache: vamos perguntar ao ngo-service' },
  'redis:ngo-cache-error': { title: 'Cache de ONGs indisponível: seguimos sem ele', status: 'warn' },
  'redis:ngo-cache-store': { title: 'ONG confirmada guardada em cache por 10 min' },
  'ngo:http-200': {
    title: 'GET /ngos/{id} → 200: a ONG existe',
    explain: 'Chamada síncrona entre serviços, com timeout curto e circuit breaker.',
  },
  'ngo:http-404': { title: 'GET /ngos/{id} → 404: ONG não encontrada', status: 'warn' },
  'ngo:error': {
    title: 'ngo-service não respondeu: doação aceita mesmo assim (fail-open)',
    explain: 'Decisão de arquitetura: uma queda no cadastro de ONGs não pode impedir doações.',
    status: 'warn',
  },
  'ngo:circuit-open': {
    title: 'Circuit breaker aberto: nem chamamos o ngo-service (fail-open)',
    explain: 'Após falhas seguidas o circuito abre e protege os dois lados; depois de 15s ele testa de novo.',
    status: 'warn',
  },

  // donation-service: banco + outbox
  'postgres:tx-donation-outbox': {
    title: 'Doação + evento gravados na mesma transação (outbox)',
    explain: 'Transactional Outbox: se o SQS estiver fora, o evento espera no banco e sai quando ele voltar. Nenhuma doação fica sem notificação.',
  },
  'postgres:idempotent-replay': {
    title: 'Chave já usada: devolvemos a doação existente, sem gravar de novo',
  },
  'postgres:tx-error': { title: 'Falha ao gravar no banco', status: 'error' },
  'postgres:select': { title: 'Consulta no PostgreSQL' },
  'postgres:outbox-lookup': { title: 'Consulta ao outbox' },
  'redis:worker-lookup': { title: 'Consulta ao rastro do worker' },

  // ngo-service
  'redis:cache-hit': {
    title: 'Resposta servida do cache, sem tocar no banco',
    explain: 'Leituras repetidas saem do Redis em fração de milissegundo.',
  },
  'redis:cache-miss': { title: 'Não estava em cache' },
  'redis:cache-store': { title: 'Resultado guardado em cache' },
  'redis:cache-invalidate': {
    title: 'Cache da lista de ONGs invalidado',
    explain: 'Uma ONG nova precisa aparecer na hora para todo mundo.',
  },
  'postgres:insert': { title: 'INSERT da ONG no ngo_db' },
  'postgres:insert-conflict': { title: 'E-mail já cadastrado (restrição UNIQUE)', status: 'warn' },

  // volunteer-service
  'dynamodb:put-item': { title: 'PutItem na tabela SolidaryTechVolunteers' },
  'dynamodb:query-gsi': {
    title: 'Query no índice ngo_id-index',
    explain: 'Com o GSI lemos só os voluntários desta ONG, em vez de varrer a tabela inteira (Scan).',
  },
};

const TARGET: Record<string, NodeId> = {
  redis: 'redis',
  postgres: 'postgres',
  ngo: 'ngo',
  dynamodb: 'dynamodb',
};

const STATUS_TEXT: Record<number, string> = {
  200: 'OK',
  201: 'Created',
  400: 'Bad Request',
  404: 'Not Found',
  405: 'Method Not Allowed',
  409: 'Conflict',
  422: 'Unprocessable Entity',
  500: 'Internal Server Error',
  502: 'Bad Gateway',
  503: 'Service Unavailable',
};

export function statusOf(httpStatus: number): StepStatus {
  if (httpStatus >= 200 && httpStatus < 300) return 'ok';
  if (httpStatus >= 400 && httpStatus < 500) return 'warn';
  return 'error';
}

export function describeHop(service: NodeId, t: TimingEntry): StepInput {
  const target = TARGET[t.name];
  const known = HOPS[`${t.name}:${t.desc}`];
  let text: HopText = known ?? { title: `${t.name}: ${t.desc || 'chamada'}` };
  if (!known && t.name === 'ngo' && /^http-5\d\d$/.test(t.desc)) {
    text = {
      title: `ngo-service respondeu ${t.desc.slice(5)}: doação aceita mesmo assim (fail-open)`,
      status: 'warn',
    };
  }
  return {
    kind: 'hop',
    path: target ? [service, target] : [service],
    title: text.title,
    explain: text.explain,
    status: text.status ?? 'ok',
    durationMs: t.dur,
  };
}

/** Constrói os passos da conversa a partir do resultado real de uma chamada HTTP. */
export function buildSteps(r: CallResult<unknown>): StepInput[] {
  const svc = r.service as NodeId;
  const svcLabel = NODES[svc]?.label ?? r.service;
  const route = `${r.method} ${r.path}`;

  if (r.status === 0) {
    return [
      {
        kind: 'request',
        path: ['browser', 'gateway'],
        title: route,
        detail: 'O navegador não conseguiu falar com o gateway (rede ou timeout).',
        status: 'error',
        durationMs: r.durationMs,
      },
    ];
  }

  const request: StepInput = {
    kind: 'request',
    path: r.unreachable ? ['browser', 'gateway'] : ['browser', 'gateway', svc],
    title: route,
    detail: `Chega ao gateway em /api/${r.service}${r.path}${r.unreachable ? '' : ` e segue para o serviço de ${svcLabel}`}.`,
    status: 'info',
  };

  if (r.unreachable) {
    return [
      request,
      {
        kind: 'response',
        path: ['gateway', 'browser'],
        title: `${r.status} · serviço de ${svcLabel} indisponível`,
        detail: 'O gateway não alcançou o serviço. Os outros serviços seguem funcionando: falha isolada.',
        status: 'error',
        durationMs: r.durationMs,
      },
    ];
  }

  const hopSteps = r.timings.map((t) => describeHop(svc, t));
  const statusText = STATUS_TEXT[r.status] ?? '';
  const response: StepInput = {
    kind: 'response',
    path: [svc, 'gateway', 'browser'],
    title: `${r.status} ${statusText}${r.replayed ? ' · Idempotent-Replayed' : ''}`.trim(),
    detail: r.error?.error,
    status: statusOf(r.status),
    durationMs: r.durationMs,
  };
  return [request, ...hopSteps, response];
}
