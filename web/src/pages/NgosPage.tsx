import { Building2, ChevronDown, Mail, MapPin, Plus, Zap } from 'lucide-react';
import { useState, type FormEvent } from 'react';
import { api, type NewNgo, type Ngo } from '../api/services';
import { traceCall } from '../backstage/store';
import { CAUSES, CauseBadge, Field, Notice, Spinner, useNgos } from '../components/ui';
import { initials } from '../format';

interface Detail {
  ngo: Ngo;
  fromCache: boolean;
}

function NgoCard({ ngo }: { ngo: Ngo }) {
  const [detail, setDetail] = useState<Detail | null>(null);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);

  async function toggle() {
    if (detail) {
      setDetail(null);
      return;
    }
    setLoading(true);
    const res = await api.getNgo(ngo.id);
    traceCall(res, { title: 'Ficha da ONG', subtitle: ngo.name });
    setLoading(false);
    if (res.ok && res.data) {
      setError(null);
      setDetail({ ngo: res.data, fromCache: res.timings.some((t) => t.name === 'redis' && t.desc === 'cache-hit') });
    } else {
      setError(res.error?.error ?? 'Não foi possível abrir a ficha.');
    }
  }

  return (
    <article className="card ngo-card">
      <div className="ngo-card-top">
        <span className="avatar avatar-lg" aria-hidden="true">
          {initials(ngo.name)}
        </span>
        <div>
          <h3>{ngo.name}</h3>
          <p className="ngo-meta">
            <CauseBadge cause={ngo.cause} />
            <span>
              <MapPin size={12} aria-hidden="true" /> {ngo.city}
            </span>
          </p>
        </div>
      </div>
      <button className="text-btn" onClick={toggle} aria-expanded={!!detail}>
        {loading ? <Spinner /> : <ChevronDown size={15} className={detail ? 'rot' : ''} aria-hidden="true" />}
        {detail ? 'Fechar ficha' : 'Ver ficha completa'}
      </button>
      {error && <Notice tone="error">{error}</Notice>}
      {detail && (
        <dl className="ngo-detail">
          <div>
            <dt>Contato</dt>
            <dd>
              <Mail size={13} aria-hidden="true" /> {detail.ngo.email}
            </dd>
          </div>
          <div>
            <dt>Parceira desde</dt>
            <dd>{new Date(detail.ngo.created_at).toLocaleDateString('pt-BR')}</dd>
          </div>
          <div>
            <dt>Origem da resposta</dt>
            <dd className={detail.fromCache ? 'from-cache' : ''}>
              {detail.fromCache ? (
                <>
                  <Zap size={13} aria-hidden="true" /> cache Redis
                </>
              ) : (
                'banco de dados'
              )}
            </dd>
          </div>
        </dl>
      )}
    </article>
  );
}

const EMPTY: NewNgo = { name: '', email: '', cause: CAUSES[0], city: '' };

function NgoForm({ onCreated }: { onCreated: (n: Ngo) => void }) {
  const [form, setForm] = useState<NewNgo>(EMPTY);
  const [busy, setBusy] = useState(false);
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [message, setMessage] = useState<{ tone: 'success' | 'error'; text: string } | null>(null);

  const set = (k: keyof NewNgo) => (e: { target: { value: string } }) => setForm((f) => ({ ...f, [k]: e.target.value }));

  async function submit(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    setMessage(null);
    const res = await api.createNgo(form);
    traceCall(res, { title: 'Cadastro de ONG', subtitle: form.name || '(sem nome)' });
    setBusy(false);
    if (res.ok && res.data) {
      setErrors({});
      setForm(EMPTY);
      setMessage({ tone: 'success', text: `${res.data.name} agora faz parte da rede SolidaryTech!` });
      onCreated(res.data);
    } else {
      setErrors(res.error?.details ?? (res.status === 409 ? { email: res.error?.error ?? 'E-mail já cadastrado' } : {}));
      setMessage({ tone: 'error', text: res.error?.error ?? 'Não foi possível cadastrar.' });
    }
  }

  return (
    <form className="card ngo-form" onSubmit={submit} noValidate>
      <h2>
        <Building2 size={20} aria-hidden="true" /> Cadastre sua ONG
      </h2>
      <p className="muted">Receba doações e voluntários pela plataforma. Leva menos de um minuto.</p>
      <div className="form-grid">
        <Field label="Nome da ONG" htmlFor="ngo-name" error={errors.name}>
          <input id="ngo-name" value={form.name} onChange={set('name')} maxLength={150} />
        </Field>
        <Field label="E-mail de contato" htmlFor="ngo-email" error={errors.email}>
          <input id="ngo-email" type="email" value={form.email} onChange={set('email')} maxLength={100} />
        </Field>
        <Field label="Causa" htmlFor="ngo-cause" error={errors.cause}>
          <select id="ngo-cause" value={form.cause} onChange={set('cause')}>
            {CAUSES.map((c) => (
              <option key={c}>{c}</option>
            ))}
          </select>
        </Field>
        <Field label="Cidade" htmlFor="ngo-city" error={errors.city}>
          <input id="ngo-city" value={form.city} onChange={set('city')} maxLength={100} />
        </Field>
      </div>
      {message && <Notice tone={message.tone}>{message.text}</Notice>}
      <button className="btn btn-primary" type="submit" disabled={busy}>
        {busy ? <Spinner /> : <Plus size={17} aria-hidden="true" />} Cadastrar ONG
      </button>
    </form>
  );
}

export function NgosPage() {
  const { ngos, loading, error, setNgos } = useNgos();
  return (
    <div className="page">
      <section className="page-head">
        <p className="eyebrow">Rede de parceiras</p>
        <h1>ONGs que transformam</h1>
        <p className="lead">Organizações verificadas que recebem doações e voluntários pela SolidaryTech.</p>
      </section>
      {loading && (
        <p className="muted">
          <Spinner /> Carregando ONGs…
        </p>
      )}
      {error && <Notice tone="error">{error}</Notice>}
      <div className="ngo-grid">
        {ngos.map((n) => (
          <NgoCard key={n.id} ngo={n} />
        ))}
      </div>
      <NgoForm onCreated={(n) => setNgos((all) => [n, ...all])} />
    </div>
  );
}
