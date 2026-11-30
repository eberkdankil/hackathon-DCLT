import { HandHeart, Users } from 'lucide-react';
import { useEffect, useState, type FormEvent } from 'react';
import { api, type Volunteer } from '../api/services';
import { traceCall } from '../backstage/store';
import { Field, Notice, Spinner, useNgos } from '../components/ui';
import { initials, timeAgo } from '../format';

export function VolunteerPage() {
  const { ngos, error: ngosError } = useNgos();
  const [ngoId, setNgoId] = useState<number | null>(null);
  const [name, setName] = useState('');
  const [email, setEmail] = useState('');
  const [busy, setBusy] = useState(false);
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [message, setMessage] = useState<{ tone: 'success' | 'error'; text: string } | null>(null);
  const [volunteers, setVolunteers] = useState<Volunteer[] | null>(null);
  const [listError, setListError] = useState<string | null>(null);

  const ngo = ngos.find((n) => n.id === ngoId);

  useEffect(() => {
    if (ngoId === null && ngos.length) setNgoId(ngos[0].id);
  }, [ngos, ngoId]);

  async function loadVolunteers(id: number, ngoName: string) {
    setVolunteers(null);
    const res = await api.listVolunteers(id);
    traceCall(res, { title: 'Voluntários da ONG', subtitle: ngoName });
    if (res.ok && res.data) {
      setVolunteers(res.data);
      setListError(null);
    } else {
      setVolunteers([]);
      setListError(res.unreachable ? 'O serviço de voluntariado está fora do ar no momento.' : (res.error?.error ?? 'Erro ao carregar'));
    }
  }

  useEffect(() => {
    if (ngo) void loadVolunteers(ngo.id, ngo.name);
  }, [ngo?.id]); // recarrega só quando a ONG selecionada muda

  async function submit(e: FormEvent) {
    e.preventDefault();
    if (!ngo) return;
    setBusy(true);
    setMessage(null);
    const res = await api.registerVolunteer({ name, email, ngo_id: ngo.id });
    traceCall(res, { title: 'Inscrição de voluntário', subtitle: `em ${ngo.name}` });
    setBusy(false);
    if (res.ok && res.data) {
      setErrors({});
      setName('');
      setEmail('');
      setMessage({ tone: 'success', text: `Inscrição confirmada! ${ngo.name} vai entrar em contato.` });
      setVolunteers((v) => [res.data!, ...(v ?? [])]);
    } else {
      setErrors(res.error?.details ?? {});
      setMessage({ tone: 'error', text: res.error?.error ?? 'Não foi possível concluir a inscrição.' });
    }
  }

  return (
    <div className="page">
      <section className="page-head">
        <p className="eyebrow">Doe seu tempo</p>
        <h1>Seja voluntário</h1>
        <p className="lead">Algumas horas por mês mudam a rotina de uma ONG. Escolha uma causa e inscreva-se.</p>
      </section>

      {ngosError && <Notice tone="error">{ngosError}</Notice>}

      <div className="volunteer-layout">
        <form className="card" onSubmit={submit} noValidate>
          <h2>
            <HandHeart size={20} aria-hidden="true" /> Inscrição
          </h2>
          <Field label="ONG" htmlFor="vol-ngo">
            <select id="vol-ngo" value={ngoId ?? ''} onChange={(e) => setNgoId(Number(e.target.value))}>
              {ngos.map((n) => (
                <option key={n.id} value={n.id}>
                  {n.name} · {n.city}
                </option>
              ))}
            </select>
          </Field>
          <Field label="Seu nome" htmlFor="vol-name" error={errors.name}>
            <input id="vol-name" value={name} onChange={(e) => setName(e.target.value)} maxLength={150} autoComplete="name" />
          </Field>
          <Field label="Seu e-mail" htmlFor="vol-email" error={errors.email}>
            <input id="vol-email" type="email" value={email} onChange={(e) => setEmail(e.target.value)} maxLength={100} autoComplete="email" />
          </Field>
          {message && <Notice tone={message.tone}>{message.text}</Notice>}
          <button className="btn btn-primary" type="submit" disabled={busy || !ngo}>
            {busy ? <Spinner /> : <HandHeart size={17} aria-hidden="true" />} Quero ajudar
          </button>
        </form>

        <section className="card">
          <h2>
            <Users size={20} aria-hidden="true" /> Quem já está ajudando{ngo ? ` · ${ngo.name}` : ''}
          </h2>
          {volunteers === null && (
            <p className="muted">
              <Spinner /> Carregando…
            </p>
          )}
          {listError && <Notice tone="error">{listError}</Notice>}
          {volunteers && volunteers.length === 0 && !listError && <p className="muted">Ninguém ainda. Que tal ser a primeira pessoa?</p>}
          {volunteers && volunteers.length > 0 && (
            <ul className="recent-list">
              {volunteers.map((v) => (
                <li key={v.volunteer_id}>
                  <span className="avatar avatar-sm tone-amber" aria-hidden="true">
                    {initials(v.name)}
                  </span>
                  <span className="recent-text">
                    <strong>{v.name}</strong>
                  </span>
                  <span className="muted">{timeAgo(v.registered_at)}</span>
                </li>
              ))}
            </ul>
          )}
        </section>
      </div>
    </div>
  );
}
