/** Componentes da arquitetura desenhados no diagrama dos bastidores. */
export type NodeId =
  | 'browser'
  | 'gateway'
  | 'ngo'
  | 'donation'
  | 'volunteer'
  | 'postgres'
  | 'redis'
  | 'sqs'
  | 'worker'
  | 'dynamodb';

export interface NodeDef {
  id: NodeId;
  label: string;
  sub: string;
  x: number;
  y: number;
  color: string;
}

// Coordenadas no viewBox 500 x 410 do diagrama.
export const NODES: Record<NodeId, NodeDef> = {
  browser: { id: 'browser', label: 'Você', sub: 'navegador', x: 250, y: 34, color: 'var(--svc-browser)' },
  gateway: { id: 'gateway', label: 'Gateway', sub: 'nginx', x: 250, y: 104, color: 'var(--svc-gateway)' },
  ngo: { id: 'ngo', label: 'ONGs', sub: 'Python', x: 96, y: 190, color: 'var(--svc-ngo)' },
  donation: { id: 'donation', label: 'Doações', sub: 'Go · hot path', x: 250, y: 190, color: 'var(--svc-donation)' },
  volunteer: { id: 'volunteer', label: 'Voluntários', sub: 'Python', x: 404, y: 190, color: 'var(--svc-volunteer)' },
  postgres: { id: 'postgres', label: 'Postgres', sub: 'SQL', x: 66, y: 286, color: 'var(--svc-postgres)' },
  redis: { id: 'redis', label: 'Redis', sub: 'cache', x: 188, y: 286, color: 'var(--svc-redis)' },
  sqs: { id: 'sqs', label: 'SQS', sub: 'fila + DLQ', x: 312, y: 286, color: 'var(--svc-sqs)' },
  dynamodb: { id: 'dynamodb', label: 'DynamoDB', sub: 'NoSQL', x: 434, y: 286, color: 'var(--svc-dynamodb)' },
  worker: { id: 'worker', label: 'Worker', sub: 'notificações', x: 312, y: 372, color: 'var(--svc-worker)' },
};

export const EDGES: [NodeId, NodeId][] = [
  ['browser', 'gateway'],
  ['gateway', 'ngo'],
  ['gateway', 'donation'],
  ['gateway', 'volunteer'],
  ['donation', 'ngo'],
  ['ngo', 'postgres'],
  ['ngo', 'redis'],
  ['donation', 'redis'],
  ['donation', 'postgres'],
  ['donation', 'sqs'],
  ['sqs', 'worker'],
  ['worker', 'redis'],
  ['volunteer', 'dynamodb'],
];

export const edgeKey = (a: NodeId, b: NodeId) => (a < b ? `${a}~${b}` : `${b}~${a}`);

/** Pares consecutivos de um caminho: [a,b,c] -> [[a,b],[b,c]]. */
export function hops(path: NodeId[]): [NodeId, NodeId][] {
  const out: [NodeId, NodeId][] = [];
  for (let i = 0; i < path.length - 1; i++) out.push([path[i], path[i + 1]]);
  return out;
}
