import { AlertTriangle, CheckCircle2, Info, Loader2 } from 'lucide-react';
import { useCallback, useEffect, useState, type ReactNode } from 'react';
import { api, type Ngo } from '../api/services';

export function Field({
  label,
  error,
  hint,
  children,
  htmlFor,
}: {
  label: string;
  error?: string;
  hint?: string;
  htmlFor: string;
  children: ReactNode;
}) {
  return (
    <div className={`field${error ? ' has-error' : ''}`}>
      <label htmlFor={htmlFor}>{label}</label>
      {children}
      {error ? (
        <p className="field-error" id={`${htmlFor}-error`}>
          {error}
        </p>
      ) : (
        hint && <p className="field-hint">{hint}</p>
      )}
    </div>
  );
}

export function Notice({ tone, children }: { tone: 'success' | 'error' | 'info'; children: ReactNode }) {
  const Icon = tone === 'success' ? CheckCircle2 : tone === 'error' ? AlertTriangle : Info;
  return (
    <div className={`notice notice-${tone}`} role={tone === 'error' ? 'alert' : 'status'}>
      <Icon size={18} aria-hidden="true" />
      <div>{children}</div>
    </div>
  );
}

export function Spinner({ label = 'Carregando' }: { label?: string }) {
  return <Loader2 className="spin" size={16} aria-label={label} />;
}

const CAUSE_TONES = ['coral', 'green', 'amber', 'plum', 'sky'] as const;

export function causeTone(cause: string) {
  let h = 0;
  for (const ch of cause) h = (h * 31 + ch.charCodeAt(0)) >>> 0;
  return CAUSE_TONES[h % CAUSE_TONES.length];
}

export function CauseBadge({ cause }: { cause: string }) {
  return <span className={`cause-badge tone-${causeTone(cause)}`}>{cause}</span>;
}

export const CAUSES = [
  'Educação',
  'Proteção Animal',
  'Fome e Segurança Alimentar',
  'Saúde',
  'Meio Ambiente',
  'Moradia',
  'Cultura e Esporte',
  'Direitos Humanos',
];

/** Lista de ONGs (carregamento silencioso: não vira conversa nos bastidores). */
export function useNgos() {
  const [ngos, setNgos] = useState<Ngo[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);

  const reload = useCallback(async () => {
    setLoading(true);
    const res = await api.listNgos();
    if (res.ok && res.data) {
      setNgos(res.data);
      setError(null);
    } else {
      setError(res.unreachable ? 'O serviço de ONGs está fora do ar no momento.' : (res.error?.error ?? 'Erro ao carregar ONGs'));
    }
    setLoading(false);
  }, []);

  useEffect(() => {
    void reload();
  }, [reload]);

  return { ngos, loading, error, reload, setNgos };
}
