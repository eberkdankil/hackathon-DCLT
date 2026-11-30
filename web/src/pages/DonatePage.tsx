import { Check, Copy, HeartHandshake, Loader2, MapPin, RotateCcw, Send } from 'lucide-react';
import { useCallback, useEffect, useMemo, useState, type FormEvent } from 'react';
import { api, type Donation, type NewDonation, type Ngo } from '../api/services';
import { followDonation } from '../backstage/journey';
import { rememberDonation, traceCall, useConversation, type JourneyState } from '../backstage/store';
import { CauseBadge, Field, Notice, Spinner, useNgos } from '../components/ui';
import { brl, initials, parseAmount, timeAgo, uuid } from '../format';

const PRESETS = [20, 50, 100, 250];

interface Receipt {
  donation: Donation;
  ngo: Ngo;
  convId: string;
  body: NewDonation;
  key: string;
}

function JourneyItem({ state, label, doneLabel }: { state: JourneyState | 'done'; label: string; doneLabel?: string }) {
  const text: Record<string, string> = {
    pending: 'aguardando…',
    retrying: 'fila indisponível, tentando de novo',
    done: doneLabel ?? 'concluído',
    unknown: 'sem rastreio (Redis desativado)',
    timeout: 'ainda em andamento',
  };
  return (
    <li className={`journey-item j-${state}`}>
      <span className="journey-dot" aria-hidden="true">
        {state === 'done' ? <Check size={14} /> : state === 'pending' || state === 'retrying' ? <Loader2 size={14} className="spin" /> : null}
      </span>
      <span>
        <strong>{label}</strong>
        <small>{text[state]}</small>
      </span>
    </li>
  );
}

function ReceiptCard({ receipt, onReset }: { receipt: Receipt; onReset: () => void }) {
  const conv = useConversation(receipt.convId);
  const journey = conv?.journey;
  const [replay, setReplay] = useState<{ state: 'idle' | 'busy' | 'same' | 'other'; id?: number }>({ state: 'idle' });

  async function doubleClick() {
    setReplay({ state: 'busy' });
    const res = await api.createDonation(receipt.body, receipt.key);
    traceCall(res, { title: 'Clique duplo: mesma Idempotency-Key', subtitle: `${brl(receipt.body.amount)} para ${receipt.ngo.name}` });
    setReplay({ state: res.ok && res.data?.id === receipt.donation.id ? 'same' : 'other', id: res.data?.id });
  }

  return (
    <section className="card receipt" aria-live="polite">
      <div className="receipt-hero">
        <span className="receipt-icon" aria-hidden="true">
          <HeartHandshake size={28} />
        </span>
        <div>
          <p className="eyebrow">Doação nº {receipt.donation.id}</p>
          <h2>Obrigado, {receipt.donation.donor_name.split(' ')[0]}!</h2>
          <p>
            Sua doação de <strong>{brl(receipt.donation.amount)}</strong> para <strong>{receipt.ngo.name}</strong> foi registrada.
          </p>
        </div>
      </div>

      <ol className="journey" aria-label="Caminho da sua doação">
        <JourneyItem state="done" label="Doação registrada" doneLabel="salva com segurança no banco" />
        <JourneyItem state={journey?.published ?? 'pending'} label="Evento publicado na fila" doneLabel="DonationCreated no SQS" />
        <JourneyItem state={journey?.processed ?? 'pending'} label="ONG notificada" doneLabel="o worker avisou a ONG" />
      </ol>

      <div className="receipt-actions">
        <button className="btn btn-secondary" onClick={doubleClick} disabled={replay.state === 'busy'}>
          {replay.state === 'busy' ? <Spinner /> : <Copy size={16} aria-hidden="true" />} Simular clique duplo
        </button>
        <button className="btn btn-ghost" onClick={onReset}>
          <RotateCcw size={16} aria-hidden="true" /> Fazer outra doação
        </button>
      </div>
      {replay.state === 'same' && (
        <Notice tone="success">
          Reconhecemos o pedido repetido e devolvemos a mesma doação (nº {replay.id}). <strong>Nada foi duplicado.</strong>
        </Notice>
      )}
      {replay.state === 'other' && <Notice tone="error">A repetição não foi reconhecida como o mesmo pedido.</Notice>}
    </section>
  );
}

function useRecentDonations() {
  const [items, setItems] = useState<Donation[]>([]);
  const reload = useCallback(async () => {
    const res = await api.listDonations(200);
    if (res.ok && res.data) setItems(res.data);
  }, []);
  useEffect(() => {
    void reload();
  }, [reload]);
  return { items, reload };
}

export function DonatePage() {
  const { ngos, loading, error: ngosError, reload: reloadNgos } = useNgos();
  const recent = useRecentDonations();
  const [ngoId, setNgoId] = useState<number | null>(null);
  const [preset, setPreset] = useState<number | null>(50);
  const [custom, setCustom] = useState('');
  const [name, setName] = useState('');
  const [submitting, setSubmitting] = useState(false);
  const [formError, setFormError] = useState<string | null>(null);
  const [fieldErrors, setFieldErrors] = useState<Record<string, string>>({});
  const [receipt, setReceipt] = useState<Receipt | null>(null);

  const amount = preset ?? parseAmount(custom);
  const selected = ngos.find((n) => n.id === ngoId) ?? null;
  const totals = useMemo(() => {
    const sum = recent.items.reduce((acc, d) => acc + Number(d.amount), 0);
    return { sum, count: recent.items.length };
  }, [recent.items]);

  async function submit(e: FormEvent) {
    e.preventDefault();
    const errs: Record<string, string> = {};
    if (!selected) errs.ngo_id = 'Escolha uma ONG para receber sua doação.';
    if (!amount) errs.amount = 'Informe um valor maior que zero, com até 2 casas decimais.';
    if (!name.trim()) errs.donor_name = 'Conte para a ONG quem está doando.';
    setFieldErrors(errs);
    setFormError(null);
    if (Object.keys(errs).length || !selected || !amount) return;

    setSubmitting(true);
    const body: NewDonation = { ngo_id: selected.id, amount, donor_name: name.trim() };
    const key = uuid();
    const res = await api.createDonation(body, key);
    const convId = traceCall(res, { title: `Doação de ${brl(amount)}`, subtitle: `para ${selected.name}` });
    setSubmitting(false);

    if (res.ok && res.data) {
      rememberDonation({ body, key, ngoName: selected.name });
      setReceipt({ donation: res.data, ngo: selected, convId, body, key });
      void followDonation(convId, res.data.id);
      void recent.reload();
    } else {
      setFormError(
        res.unreachable
          ? 'O serviço de doações está temporariamente fora do ar. Nada foi cobrado; tente de novo em instantes.'
          : (res.error?.error ?? 'Não foi possível registrar a doação.'),
      );
      setFieldErrors(res.error?.details ?? {});
    }
  }

  function reset() {
    setReceipt(null);
    setName('');
    setCustom('');
    setPreset(50);
  }

  return (
    <div className="page">
      <section className="hero">
        <p className="eyebrow">Plataforma SolidaryTech</p>
        <h1>
          Cada doação é uma <em>conversa</em>.
        </h1>
        <p className="lead">
          Escolha uma ONG, doe em segundos e veja nos bastidores como nossos microsserviços conversam para levar sua ajuda até lá.
        </p>
        <dl className="stats">
          <div>
            <dt>arrecadados</dt>
            <dd>{brl(totals.sum)}</dd>
          </div>
          <div>
            <dt>doações</dt>
            <dd>{totals.count}</dd>
          </div>
          <div>
            <dt>ONGs parceiras</dt>
            <dd>{ngos.length}</dd>
          </div>
        </dl>
      </section>

      {receipt ? (
        <ReceiptCard receipt={receipt} onReset={reset} />
      ) : (
        <form className="card donate-form" onSubmit={submit} noValidate>
          <fieldset>
            <legend>
              <span className="step-num">1</span> Escolha uma ONG
            </legend>
            {loading && (
              <p className="muted">
                <Spinner /> Carregando ONGs…
              </p>
            )}
            {ngosError && (
              <Notice tone="error">
                {ngosError}{' '}
                <button type="button" className="text-btn" onClick={reloadNgos}>
                  tentar de novo
                </button>
              </Notice>
            )}
            <div className="ngo-options" role="radiogroup" aria-describedby={fieldErrors.ngo_id ? 'ngo-error' : undefined}>
              {ngos.map((n) => (
                <label key={n.id} className={`ngo-option${ngoId === n.id ? ' is-selected' : ''}`}>
                  <input type="radio" name="ngo" value={n.id} checked={ngoId === n.id} onChange={() => setNgoId(n.id)} />
                  <span className="avatar" aria-hidden="true">
                    {initials(n.name)}
                  </span>
                  <span className="ngo-option-text">
                    <strong>{n.name}</strong>
                    <span className="ngo-meta">
                      <CauseBadge cause={n.cause} />
                      <span>
                        <MapPin size={12} aria-hidden="true" /> {n.city}
                      </span>
                    </span>
                  </span>
                </label>
              ))}
            </div>
            {fieldErrors.ngo_id && (
              <p className="field-error" id="ngo-error">
                {fieldErrors.ngo_id}
              </p>
            )}
          </fieldset>

          <fieldset>
            <legend>
              <span className="step-num">2</span> Quanto você quer doar?
            </legend>
            <div className="amount-options">
              {PRESETS.map((v) => (
                <button
                  type="button"
                  key={v}
                  className={`chip${preset === v ? ' is-selected' : ''}`}
                  aria-pressed={preset === v}
                  onClick={() => {
                    setPreset(v);
                    setCustom('');
                  }}
                >
                  {brl(v)}
                </button>
              ))}
              <div className={`chip chip-input${preset === null ? ' is-selected' : ''}`}>
                <span aria-hidden="true">R$</span>
                <input
                  aria-label="Outro valor em reais"
                  inputMode="decimal"
                  placeholder="outro valor"
                  value={custom}
                  onFocus={() => setPreset(null)}
                  onChange={(e) => {
                    setPreset(null);
                    setCustom(e.target.value);
                  }}
                />
              </div>
            </div>
            {fieldErrors.amount && <p className="field-error">{fieldErrors.amount}</p>}
          </fieldset>

          <fieldset>
            <legend>
              <span className="step-num">3</span> Quem está doando?
            </legend>
            <Field label="Seu nome" htmlFor="donor-name" error={fieldErrors.donor_name} hint="Aparece para a ONG na notificação.">
              <input
                id="donor-name"
                value={name}
                maxLength={100}
                autoComplete="name"
                onChange={(e) => setName(e.target.value)}
                aria-invalid={!!fieldErrors.donor_name}
              />
            </Field>
          </fieldset>

          {formError && <Notice tone="error">{formError}</Notice>}

          <button className="btn btn-primary btn-lg" type="submit" disabled={submitting}>
            {submitting ? <Spinner label="Enviando" /> : <Send size={18} aria-hidden="true" />}
            {amount && selected ? `Doar ${brl(amount)} para ${selected.name}` : 'Doar agora'}
          </button>
        </form>
      )}

      <section className="card recent">
        <h2>Doações recentes</h2>
        {recent.items.length === 0 ? (
          <p className="muted">Seja a primeira pessoa a doar hoje.</p>
        ) : (
          <ul className="recent-list">
            {recent.items.slice(0, 6).map((d) => (
              <li key={d.id}>
                <span className="avatar avatar-sm" aria-hidden="true">
                  {initials(d.donor_name)}
                </span>
                <span className="recent-text">
                  <strong>{d.donor_name}</strong> doou <strong>{brl(Number(d.amount))}</strong> para{' '}
                  {ngos.find((n) => n.id === d.ngo_id)?.name ?? `a ONG nº ${d.ngo_id}`}
                </span>
                <span className="muted">{timeAgo(d.created_at)}</span>
              </li>
            ))}
          </ul>
        )}
      </section>
    </div>
  );
}
