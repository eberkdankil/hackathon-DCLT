import { api } from '../api/services';
import { formatMs } from '../format';
import { appendSteps, setJourney } from './store';

const sleep = (ms: number) => new Promise((r) => setTimeout(r, ms));

function offset(fromIso: string, toIso: string) {
  const ms = Date.parse(toIso) - Date.parse(fromIso);
  return Number.isFinite(ms) ? `+${formatMs(Math.max(ms, 0))} após a doação` : undefined;
}

/**
 * Acompanha a parte assíncrona de uma doação consultando GET /donations/{id}/events:
 * outbox -> SQS (relay) -> worker. Cada avanço vira um passo animado nos bastidores.
 */
export async function followDonation(convId: string, donationId: number) {
  setJourney(convId, { donationId, published: 'pending', processed: 'pending' });

  let attemptsSeen = 0;
  let published = false;

  for (let i = 0; i < 60; i++) {
    await sleep(i < 6 ? 450 : 1000);
    const res = await api.donationEvents(donationId);
    if (!res.ok || !res.data) continue;
    const e = res.data;

    if (!published && e.attempts > attemptsSeen) {
      attemptsSeen = e.attempts;
      setJourney(convId, { published: 'retrying' });
      appendSteps(convId, [
        {
          kind: 'async',
          path: ['donation', 'sqs'],
          title: `Tentativa ${e.attempts} de publicar no SQS falhou`,
          detail: 'O evento continua salvo no outbox; o relay tenta de novo com backoff exponencial (1s, 2s, 4s...).',
          explain: e.last_error ?? undefined,
          status: 'warn',
        },
      ]);
    }

    if (!published && e.published_at) {
      published = true;
      setJourney(convId, { published: 'done' });
      appendSteps(convId, [
        {
          kind: 'async',
          path: ['donation', 'sqs'],
          title: `Relay do outbox publicou ${e.event_type} no SQS`,
          detail: e.attempts > 0 ? `Entregue após ${e.attempts} tentativa(s) com falha: nada se perdeu.` : undefined,
          explain: 'A resposta ao doador não espera a fila: o evento segue em segundo plano.',
          status: 'ok',
          offsetLabel: offset(e.created_at, e.published_at),
        },
      ]);
    }

    if (published && e.processed_at) {
      setJourney(convId, { processed: 'done' });
      appendSteps(convId, [
        {
          kind: 'async',
          path: ['sqs', 'worker'],
          title: 'Worker consumiu a mensagem e notificou a ONG',
          explain: 'Consumidor separado, escalável pelo tamanho da fila. Mensagens inválidas vão para a DLQ após 5 tentativas.',
          status: 'ok',
          offsetLabel: offset(e.created_at, e.processed_at),
        },
        {
          kind: 'async',
          path: ['worker', 'redis'],
          title: 'event_id marcado como processado',
          explain: 'A entrega é at-least-once: se a mensagem chegar de novo, o worker reconhece e ignora.',
          status: 'ok',
        },
      ]);
      return;
    }

    if (published && e.worker_tracking === 'unavailable') {
      setJourney(convId, { processed: 'unknown' });
      return;
    }
  }

  setJourney(convId, published ? { processed: 'timeout' } : { published: 'timeout', processed: 'timeout' });
  appendSteps(convId, [
    {
      kind: 'async',
      path: published ? ['sqs', 'worker'] : ['donation', 'sqs'],
      title: published ? 'Worker ainda não processou o evento' : 'Evento ainda aguardando no outbox',
      detail: published
        ? 'A mensagem segue na fila e será processada quando o worker voltar.'
        : 'O SQS parece indisponível. A doação está salva e o evento sai assim que a fila voltar.',
      status: 'warn',
    },
  ]);
}
