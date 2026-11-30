import { Activity, Building2, HandHeart, HeartHandshake } from 'lucide-react';
import { useEffect, useState } from 'react';
import { Backstage } from './backstage/Backstage';
import { useBackstage } from './backstage/store';
import { Logo } from './brand/Logo';
import { DonatePage } from './pages/DonatePage';
import { NgosPage } from './pages/NgosPage';
import { VolunteerPage } from './pages/VolunteerPage';

type Tab = 'doar' | 'ongs' | 'voluntariado';

const TABS: { id: Tab; label: string; icon: typeof HeartHandshake }[] = [
  { id: 'doar', label: 'Doar', icon: HeartHandshake },
  { id: 'ongs', label: 'ONGs', icon: Building2 },
  { id: 'voluntariado', label: 'Seja voluntário', icon: HandHeart },
];

function readTab(): Tab {
  const h = window.location.hash.replace('#', '');
  return TABS.some((t) => t.id === h) ? (h as Tab) : 'doar';
}

function useHashTab(): [Tab, (t: Tab) => void] {
  const [tab, setTab] = useState<Tab>(readTab);
  useEffect(() => {
    const onHash = () => setTab(readTab());
    window.addEventListener('hashchange', onHash);
    return () => window.removeEventListener('hashchange', onHash);
  }, []);
  return [tab, (t) => (window.location.hash = t)];
}

/** Resumo da saúde: quantos componentes estão no ar. */
function HealthSummary() {
  const health = useBackstage((s) => s.health);
  const values = Object.values(health);
  const down = values.filter((v) => v === 'down').length;
  const known = values.filter((v) => v !== 'unknown').length;
  const tone = down > 0 ? 'down' : known <= 1 ? 'unknown' : 'up';
  const text = down > 0 ? `${down} componente(s) fora do ar` : known <= 1 ? 'verificando…' : 'todos os sistemas no ar';
  return (
    <span className={`health-summary health-${tone}`}>
      <span className="legend-dot" aria-hidden="true" />
      {text}
    </span>
  );
}

export default function App() {
  const [tab, setTab] = useHashTab();
  const [panelOpen, setPanelOpen] = useState(false);
  const conversations = useBackstage((s) => s.conversations.length);

  useEffect(() => {
    window.scrollTo({ top: 0 });
  }, [tab]);

  return (
    <>
      <a className="skip-link" href="#conteudo">
        Pular para o conteúdo
      </a>
      <header className="app-header">
        <div className="header-inner">
          <a href="#doar" className="brand-link" aria-label="SolidaryTech, página inicial">
            <Logo />
          </a>
          <nav className="tabs" aria-label="Seções">
            {TABS.map(({ id, label, icon: Icon }) => (
              <button key={id} className={`tab${tab === id ? ' is-active' : ''}`} aria-current={tab === id ? 'page' : undefined} onClick={() => setTab(id)}>
                <Icon size={17} aria-hidden="true" />
                <span>{label}</span>
              </button>
            ))}
          </nav>
          <HealthSummary />
        </div>
      </header>

      <div className="layout">
        <main id="conteudo" className="content">
          {tab === 'doar' && <DonatePage />}
          {tab === 'ongs' && <NgosPage />}
          {tab === 'voluntariado' && <VolunteerPage />}
          <footer className="footer">
            <Logo size={22} />
            <p>Projeto acadêmico · Hackathon Fase 5 · Microsserviços em Go e Python, conversando ao vivo.</p>
          </footer>
        </main>
        <Backstage open={panelOpen} onClose={() => setPanelOpen(false)} />
      </div>

      <button className="backstage-fab" onClick={() => setPanelOpen(true)} aria-label="Abrir bastidores ao vivo">
        <Activity size={18} aria-hidden="true" /> Bastidores
        {conversations > 0 && <span className="fab-count">{conversations}</span>}
      </button>
    </>
  );
}
