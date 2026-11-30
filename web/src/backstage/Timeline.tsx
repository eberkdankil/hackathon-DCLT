import { AlertTriangle, ArrowRight, CheckCircle2, CircleDot, XCircle } from 'lucide-react';
import { useEffect, useState } from 'react';
import { formatMs, timeAgo } from '../format';
import { NODES } from './catalog';
import { useBackstage, type Conversation, type Step } from './store';
import type { StepStatus } from './steps';

const STATUS_ICON: Record<StepStatus, typeof CheckCircle2> = {
  ok: CheckCircle2,
  warn: AlertTriangle,
  error: XCircle,
  info: CircleDot,
};

const STATUS_LABEL: Record<StepStatus, string> = {
  ok: 'sucesso',
  warn: 'atenção',
  error: 'erro',
  info: 'requisição',
};

function Route({ step }: { step: Step }) {
  return (
    <span className="route">
      {step.path.map((id, i) => (
        <span key={`${id}-${i}`} className="route-part">
          {i > 0 && <ArrowRight size={11} aria-hidden="true" />}
          <span className="route-node" style={{ ['--node-color' as string]: NODES[id].color }}>
            {NODES[id].label}
          </span>
        </span>
      ))}
    </span>
  );
}

function StepRow({ step, active }: { step: Step; active: boolean }) {
  const Icon = STATUS_ICON[step.status];
  const timing = step.offsetLabel ?? formatMs(step.durationMs);
  return (
    <li className={`step status-${step.status} kind-${step.kind}${active ? ' is-active' : ''}`}>
      <Icon className="step-icon" size={15} aria-label={STATUS_LABEL[step.status]} />
      <div className="step-body">
        <div className="step-top">
          <Route step={step} />
          {timing && <span className="step-time">{timing}</span>}
        </div>
        <p className="step-title">{step.title}</p>
        {step.detail && <p className="step-detail">{step.detail}</p>}
        {step.explain && <p className="step-explain">{step.explain}</p>}
      </div>
    </li>
  );
}

function ConversationCard({ conv, activeStepId, now }: { conv: Conversation; activeStepId?: string; now: number }) {
  const visible = conv.steps.filter((s) => s.revealed);
  const pending = conv.steps.length - visible.length;
  const httpClass = conv.httpStatus >= 200 && conv.httpStatus < 300 ? 'ok' : conv.httpStatus >= 500 || conv.httpStatus === 0 ? 'error' : 'warn';
  return (
    <article className="conversation">
      <header className="conversation-head">
        <div>
          <h3>{conv.title}</h3>
          <p className="mono">{conv.subtitle}</p>
        </div>
        <div className="conversation-meta">
          <span className={`http-badge ${httpClass}`}>{conv.httpStatus || 'sem resposta'}</span>
          <span className="muted">{timeAgo(conv.startedAt, now)}</span>
        </div>
      </header>
      <ol className="steps">
        {visible.map((s) => (
          <StepRow key={s.id} step={s} active={s.id === activeStepId} />
        ))}
        {pending > 0 && <li className="step-pending">+{pending} passo(s) a caminho…</li>}
      </ol>
      {conv.requestId && <p className="request-id mono">X-Request-ID {conv.requestId.slice(0, 8)}</p>}
    </article>
  );
}

export function Timeline() {
  const conversations = useBackstage((s) => s.conversations);
  const activeStepId = useBackstage((s) => s.active?.stepId);
  const [now, setNow] = useState(Date.now());
  useEffect(() => {
    const t = setInterval(() => setNow(Date.now()), 15000);
    return () => clearInterval(t);
  }, []);

  if (conversations.length === 0) {
    return (
      <div className="timeline-empty">
        <p>Nenhuma conversa ainda.</p>
        <p className="muted">Faça uma doação, cadastre uma ONG ou use um dos experimentos acima para ver os serviços conversando.</p>
      </div>
    );
  }
  return (
    <div className="timeline">
      {conversations.map((c) => (
        <ConversationCard key={c.id} conv={c} activeStepId={activeStepId} now={now} />
      ))}
    </div>
  );
}
