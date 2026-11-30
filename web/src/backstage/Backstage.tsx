import { Copy, DatabaseZap, Ghost, Radio, Trash2, X } from 'lucide-react';
import { useState } from 'react';
import { api } from '../api/services';
import { brl, uuid } from '../format';
import { Diagram } from './Diagram';
import { followDonation } from './journey';
import { clearConversations, traceCall, useBackstage } from './store';
import { Timeline } from './Timeline';

/** Experimentos de 1 clique para demonstrar padrões de resiliência ao vivo. */
function Experiments() {
  const lastDonation = useBackstage((s) => s.lastDonation);
  const [busy, setBusy] = useState<string | null>(null);

  async function run(id: string, fn: () => Promise<void>) {
    setBusy(id);
    try {
      await fn();
    } finally {
      setBusy(null);
    }
  }

  const replay = () =>
    run('replay', async () => {
      if (!lastDonation) return;
      const res = await api.createDonation(lastDonation.body, lastDonation.key);
      traceCall(res, {
        title: 'Clique duplo: mesma Idempotency-Key',
        subtitle: `${brl(lastDonation.body.amount)} para ${lastDonation.ngoName}`,
      });
    });

  const ghostNgo = () =>
    run('ghost', async () => {
      const body = { ngo_id: 999999999, amount: 10, donor_name: 'Teste de validação' };
      const res = await api.createDonation(body, uuid());
      const convId = traceCall(res, { title: 'Doação para uma ONG que não existe', subtitle: 'ngo_id 999999999' });
      if (res.ok && res.data) void followDonation(convId, res.data.id); // fail-open: aceita e segue o fluxo
    });

  const cacheTwice = () =>
    run('cache', async () => {
      const list = await api.listNgos();
      const first = list.data?.[0];
      if (!first) return;
      const a = await api.getNgo(first.id);
      traceCall(a, { title: `Ficha da ONG (1ª leitura)`, subtitle: first.name });
      await new Promise((r) => setTimeout(r, 700));
      const b = await api.getNgo(first.id);
      traceCall(b, { title: `Ficha da ONG (2ª leitura)`, subtitle: first.name });
    });

  return (
    <section className="experiments" aria-labelledby="exp-title">
      <h3 id="exp-title">Experimentos rápidos</h3>
      <div className="experiment-grid">
        <button className="exp-btn" onClick={replay} disabled={!lastDonation || busy !== null}>
          <Copy size={16} aria-hidden="true" />
          <span>
            <strong>Clique duplo</strong>
            <small>{lastDonation ? 'Reenvia sua última doação com a mesma chave' : 'Faça uma doação primeiro'}</small>
          </span>
        </button>
        <button className="exp-btn" onClick={cacheTwice} disabled={busy !== null}>
          <DatabaseZap size={16} aria-hidden="true" />
          <span>
            <strong>Cache em ação</strong>
            <small>Lê a mesma ONG duas vezes: banco, depois Redis</small>
          </span>
        </button>
        <button className="exp-btn" onClick={ghostNgo} disabled={busy !== null}>
          <Ghost size={16} aria-hidden="true" />
          <span>
            <strong>ONG inexistente</strong>
            <small>Validação entre serviços (ngo-service responde 404)</small>
          </span>
        </button>
      </div>
      <p className="exp-hint">
        Para ver a resiliência, derrube um componente (ex.: <code>docker compose stop elasticmq</code>) e faça uma doação: o
        diagrama mostra o nó fora do ar e o outbox segurando o evento até a fila voltar.
      </p>
    </section>
  );
}

const LEGEND = [
  { cls: 'up', label: 'no ar' },
  { cls: 'degraded', label: 'degradado' },
  { cls: 'down', label: 'fora do ar' },
  { cls: 'unknown', label: 'sem dados' },
];

export function Backstage({ open, onClose }: { open: boolean; onClose: () => void }) {
  const count = useBackstage((s) => s.conversations.length);
  return (
    <aside className={`backstage${open ? ' is-open' : ''}`} aria-label="Bastidores ao vivo">
      <div className="backstage-inner">
        <header className="backstage-head">
          <div>
            <p className="eyebrow live">
              <Radio size={13} aria-hidden="true" /> ao vivo
            </p>
            <h2>Bastidores</h2>
            <p className="backstage-sub">Cada ação na plataforma vira uma conversa entre microsserviços. Acompanhe salto a salto.</p>
          </div>
          <button className="icon-btn backstage-close" onClick={onClose} aria-label="Fechar bastidores">
            <X size={18} />
          </button>
        </header>

        <div className="diagram-card">
          <Diagram />
          <ul className="legend" aria-label="Legenda de saúde dos componentes">
            {LEGEND.map((l) => (
              <li key={l.cls}>
                <span className={`legend-dot health-${l.cls}`} aria-hidden="true" />
                {l.label}
              </li>
            ))}
          </ul>
        </div>

        <Experiments />

        <div className="timeline-head">
          <h3>Conversas</h3>
          {count > 0 && (
            <button className="text-btn" onClick={clearConversations}>
              <Trash2 size={14} aria-hidden="true" /> limpar
            </button>
          )}
        </div>
        <Timeline />
      </div>
    </aside>
  );
}
