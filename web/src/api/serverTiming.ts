/** Uma entrada do header padrão Server-Timing: `nome;desc="detalhe";dur=1.23`. */
export interface TimingEntry {
  name: string;
  desc: string;
  dur: number | null;
}

/** Converte o header Server-Timing em entradas, preservando a ordem dos saltos. */
export function parseServerTiming(header: string | null): TimingEntry[] {
  if (!header) return [];
  return header
    .split(',')
    .map((part) => part.trim())
    .filter(Boolean)
    .map((part) => {
      const [rawName, ...params] = part.split(';').map((p) => p.trim());
      const entry: TimingEntry = { name: rawName, desc: '', dur: null };
      for (const param of params) {
        const eq = param.indexOf('=');
        if (eq < 0) continue;
        const key = param.slice(0, eq).trim().toLowerCase();
        let value = param.slice(eq + 1).trim();
        if (value.startsWith('"') && value.endsWith('"')) value = value.slice(1, -1);
        if (key === 'desc') entry.desc = value;
        if (key === 'dur') {
          const n = Number(value);
          entry.dur = Number.isFinite(n) ? n : null;
        }
      }
      return entry;
    });
}
