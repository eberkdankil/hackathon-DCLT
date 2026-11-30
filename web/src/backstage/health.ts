import { api } from '../api/services';
import type { NodeId } from './catalog';
import { setHealth, type NodeHealth } from './store';

const INTERVAL_MS = 4000;
const SQS_BACKLOG_SECONDS = 5;

/** Consulta a saúde de cada componente e atualiza o diagrama. */
async function poll() {
  const [ngo, donation, volunteer, worker] = await Promise.all([
    api.ngoReady(),
    api.donationStatus(),
    api.volunteerReady(),
    api.workerHealth(),
  ]);

  const h: Record<NodeId, NodeHealth> = {
    browser: 'up',
    gateway: [ngo, donation, volunteer, worker].some((r) => r.status !== 0) ? 'up' : 'down',
    ngo: ngo.unreachable ? 'down' : 'up',
    donation: donation.unreachable ? 'down' : 'up',
    volunteer: volunteer.unreachable ? 'down' : 'up',
    worker: worker.ok ? 'up' : 'down',
    postgres: 'unknown',
    redis: 'unknown',
    sqs: 'unknown',
    dynamodb: 'unknown',
  };

  // PostgreSQL: visto pelo ngo-service (readyz) e pelo donation-service (status).
  const pgViews: NodeHealth[] = [];
  if (!ngo.unreachable) pgViews.push(ngo.ok ? 'up' : 'down');
  if (donation.ok && donation.data) pgViews.push(donation.data.database === 'up' ? 'up' : 'down');
  if (pgViews.length) h.postgres = pgViews.every((v) => v === 'up') ? 'up' : pgViews.some((v) => v === 'up') ? 'degraded' : 'down';

  if (donation.ok && donation.data) {
    const d = donation.data;
    h.redis = d.redis === 'up' ? 'up' : d.redis === 'down' ? 'down' : 'unknown';
    if (d.outbox) {
      // Backlog no outbox envelhecendo = SQS (ou relay) com problema.
      h.sqs = d.outbox.pending > 0 && d.outbox.oldest_pending_seconds > SQS_BACKLOG_SECONDS ? 'down' : 'up';
    }
  }

  if (!volunteer.unreachable) h.dynamodb = volunteer.ok ? 'up' : 'down';

  setHealth(h);
}

let started = false;

export function startHealthPolling() {
  if (started) return;
  started = true;
  const tick = async () => {
    try {
      await poll();
    } finally {
      setTimeout(tick, INTERVAL_MS);
    }
  };
  void tick();
}
