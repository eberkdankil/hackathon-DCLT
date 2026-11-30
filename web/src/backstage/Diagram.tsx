import { useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
import { EDGES, NODES, edgeKey, hops, type NodeId } from './catalog';
import { HOP_MS, useBackstage, type NodeHealth } from './store';
import type { StepStatus } from './steps';

const STATUS_COLOR: Record<StepStatus, string> = {
  ok: 'var(--ok)',
  warn: 'var(--warn)',
  error: 'var(--error)',
  info: 'var(--info)',
};

const HEALTH_TEXT: Record<NodeHealth, string> = {
  up: 'no ar',
  degraded: 'degradado',
  down: 'fora do ar',
  unknown: 'sem dados',
};

const NODE_W = 114;
const NODE_H = 44;

interface PulseData {
  key: number;
  path: NodeId[];
  status: StepStatus;
}

/** Bolinha que percorre o caminho de um passo, salto a salto. */
function Pulse({ path, status, onDone }: { path: NodeId[]; status: StepStatus; onDone: () => void }) {
  const ref = useRef<SVGGElement>(null);
  useLayoutEffect(() => {
    const el = ref.current;
    if (!el) return;
    const frames = path.map((id) => ({ transform: `translate(${NODES[id].x}px, ${NODES[id].y}px)` }));
    const anim = el.animate(frames, {
      duration: Math.max(path.length - 1, 1) * HOP_MS,
      easing: 'cubic-bezier(.45,.05,.35,1)',
      fill: 'forwards',
    });
    anim.onfinish = onDone;
    return () => anim.cancel();
  }, []); // anima uma única vez, na montagem
  const color = STATUS_COLOR[status];
  return (
    <g ref={ref} className="pulse" style={{ transform: `translate(${NODES[path[0]].x}px, ${NODES[path[0]].y}px)` }}>
      <circle r="9" fill={color} opacity="0.25" />
      <circle r="4.5" fill={color} />
    </g>
  );
}

export function Diagram() {
  const active = useBackstage((s) => s.active);
  const health = useBackstage((s) => s.health);
  const [pulses, setPulses] = useState<PulseData[]>([]);

  useEffect(() => {
    if (!active || active.path.length < 2 || HOP_MS === 0) return;
    setPulses((p) => [...p.slice(-6), { key: active.seq, path: active.path, status: active.status }]);
  }, [active]);

  const activeEdges = useMemo(
    () => new Set(active ? hops(active.path).map(([a, b]) => edgeKey(a, b)) : []),
    [active],
  );
  const activeNodes = new Set(active?.path ?? []);
  const target = active?.path[active.path.length - 1];

  return (
    <svg
      className="diagram"
      viewBox="0 0 500 410"
      role="img"
      aria-label="Arquitetura da SolidaryTech: navegador, gateway, três microsserviços e suas dependências"
    >
      <g className="edges">
        {EDGES.map(([a, b]) => {
          const k = edgeKey(a, b);
          const on = activeEdges.has(k);
          return (
            <line
              key={k}
              className={`edge${on ? ' is-active' : ''}`}
              style={on && active ? { stroke: STATUS_COLOR[active.status] } : undefined}
              x1={NODES[a].x}
              y1={NODES[a].y}
              x2={NODES[b].x}
              y2={NODES[b].y}
            />
          );
        })}
      </g>

      <g className="nodes">
        {Object.values(NODES).map((n) => {
          const h = health[n.id];
          const isActive = activeNodes.has(n.id);
          const isTarget = n.id === target;
          return (
            <g
              key={n.id}
              className={`node health-${h}${isActive ? ' is-active' : ''}${isTarget ? ' is-target' : ''}`}
              transform={`translate(${n.x} ${n.y})`}
            >
              <title>{`${n.label} (${n.sub}): ${HEALTH_TEXT[h]}`}</title>
              <rect className="node-hit" x={-NODE_W / 2} y={-NODE_H / 2} width={NODE_W} height={NODE_H} rx={12} />
              {isTarget && active && (
                <rect
                  key={active.seq}
                  className="node-ring"
                  x={-NODE_W / 2 - 4}
                  y={-NODE_H / 2 - 4}
                  width={NODE_W + 8}
                  height={NODE_H + 8}
                  rx={15}
                  style={{ stroke: STATUS_COLOR[active.status] }}
                />
              )}
              <rect className="node-box" x={-NODE_W / 2} y={-NODE_H / 2} width={NODE_W} height={NODE_H} rx={11} />
              <circle cx={-NODE_W / 2 + 14} cy={0} r={5.5} fill={n.color} />
              <text className="node-label" x={-NODE_W / 2 + 26} y={-2}>
                {n.label}
              </text>
              <text className="node-sub" x={-NODE_W / 2 + 26} y={12}>
                {n.sub}
              </text>
              <circle className="health-dot" cx={NODE_W / 2 - 3} cy={-NODE_H / 2 + 3} r={5} />
            </g>
          );
        })}
      </g>

      <g className="pulses">
        {pulses.map((p) => (
          <Pulse
            key={p.key}
            path={p.path}
            status={p.status}
            onDone={() => setPulses((all) => all.filter((x) => x.key !== p.key))}
          />
        ))}
      </g>
    </svg>
  );
}
