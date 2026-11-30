import { useSyncExternalStore } from 'react';
import type { CallResult } from '../api/http';
import type { NewDonation } from '../api/services';
import type { NodeId } from './catalog';
import { buildSteps, type StepInput, type StepStatus } from './steps';

export interface Step extends StepInput {
  id: string;
  revealed: boolean;
}

export type JourneyState = 'pending' | 'retrying' | 'done' | 'unknown' | 'timeout';

/** Progresso assíncrono de uma doação: registrada -> publicada no SQS -> processada pelo worker. */
export interface Journey {
  donationId: number;
  published: JourneyState;
  processed: JourneyState;
}

export interface Conversation {
  id: string;
  title: string;
  subtitle: string;
  startedAt: number;
  requestId: string | null;
  httpStatus: number;
  steps: Step[];
  journey?: Journey;
}

export type NodeHealth = 'up' | 'degraded' | 'down' | 'unknown';

export interface ActiveStep {
  seq: number;
  stepId: string;
  path: NodeId[];
  status: StepStatus;
}

export interface LastDonation {
  body: NewDonation;
  key: string;
  ngoName: string;
}

interface State {
  conversations: Conversation[];
  active: ActiveStep | null;
  health: Record<NodeId, NodeHealth>;
  lastDonation: LastDonation | null;
}

const MAX_CONVERSATIONS = 25;
const ALL_UNKNOWN = {
  browser: 'up',
  gateway: 'unknown',
  ngo: 'unknown',
  donation: 'unknown',
  volunteer: 'unknown',
  postgres: 'unknown',
  redis: 'unknown',
  sqs: 'unknown',
  worker: 'unknown',
  dynamodb: 'unknown',
} satisfies Record<NodeId, NodeHealth>;

let state: State = { conversations: [], active: null, health: ALL_UNKNOWN, lastDonation: null };
const listeners = new Set<() => void>();

function setState(patch: Partial<State>) {
  state = { ...state, ...patch };
  listeners.forEach((l) => l());
}

function subscribe(listener: () => void) {
  listeners.add(listener);
  return () => listeners.delete(listener);
}

export function useBackstage<T>(selector: (s: State) => T): T {
  return useSyncExternalStore(subscribe, () => selector(state));
}

let idSeq = 0;
const nextId = (prefix: string) => `${prefix}-${Date.now().toString(36)}-${(idSeq++).toString(36)}`;

function updateConversation(id: string, fn: (c: Conversation) => Conversation) {
  setState({ conversations: state.conversations.map((c) => (c.id === id ? fn(c) : c)) });
}

// ---------------------------------------------------------------------------
// Player: revela os passos um a um, num ritmo que dá para acompanhar no diagrama.
// (As durações reais aparecem na timeline; a animação é desacelerada de propósito.)
// ---------------------------------------------------------------------------

const reducedMotion =
  typeof window !== 'undefined' && window.matchMedia?.('(prefers-reduced-motion: reduce)').matches;
export const HOP_MS = reducedMotion ? 0 : 380;

const queue: { convId: string; step: Step }[] = [];
let playing = false;
let activeSeq = 0;
let idleTimer: ReturnType<typeof setTimeout> | undefined;

function playNext() {
  const item = queue.shift();
  if (!item) {
    playing = false;
    idleTimer = setTimeout(() => setState({ active: null }), 900);
    return;
  }
  playing = true;
  clearTimeout(idleTimer);
  const { convId, step } = item;
  updateConversation(convId, (c) => ({
    ...c,
    steps: c.steps.map((s) => (s.id === step.id ? { ...s, revealed: true } : s)),
  }));
  setState({ active: { seq: ++activeSeq, stepId: step.id, path: step.path, status: step.status } });
  const hopsCount = Math.max(step.path.length - 1, 1);
  setTimeout(playNext, reducedMotion ? 120 : hopsCount * HOP_MS + 160);
}

function enqueue(convId: string, steps: Step[]) {
  steps.forEach((step) => queue.push({ convId, step }));
  if (!playing) playNext();
}

function toSteps(inputs: StepInput[]): Step[] {
  return inputs.map((s) => ({ ...s, id: nextId('step'), revealed: false }));
}

// ---------------------------------------------------------------------------
// API pública dos bastidores
// ---------------------------------------------------------------------------

/** Registra uma chamada real como uma conversa e anima seus passos. Devolve o id. */
export function traceCall(result: CallResult<unknown>, meta: { title: string; subtitle?: string }): string {
  const steps = toSteps(buildSteps(result));
  const conv: Conversation = {
    id: nextId('conv'),
    title: meta.title,
    subtitle: meta.subtitle ?? `${result.method} /api/${result.service}${result.path}`,
    startedAt: Date.now(),
    requestId: result.requestId,
    httpStatus: result.status,
    steps,
  };
  setState({ conversations: [conv, ...state.conversations].slice(0, MAX_CONVERSATIONS) });
  enqueue(conv.id, steps);
  return conv.id;
}

/** Acrescenta passos (ex.: eventos assíncronos) a uma conversa existente. */
export function appendSteps(convId: string, inputs: StepInput[]) {
  if (!state.conversations.some((c) => c.id === convId)) return;
  const steps = toSteps(inputs);
  updateConversation(convId, (c) => ({ ...c, steps: [...c.steps, ...steps] }));
  enqueue(convId, steps);
}

export function setJourney(convId: string, patch: Partial<Journey> & { donationId?: number }) {
  updateConversation(convId, (c) => ({
    ...c,
    journey: { donationId: 0, published: 'pending', processed: 'pending', ...c.journey, ...patch },
  }));
}

export function setHealth(health: Record<NodeId, NodeHealth>) {
  setState({ health });
}

export function rememberDonation(last: LastDonation) {
  setState({ lastDonation: last });
}

export function clearConversations() {
  queue.length = 0;
  setState({ conversations: [], active: null });
}

export function useConversation(id: string | null | undefined) {
  return useBackstage((s) => (id ? s.conversations.find((c) => c.id === id) : undefined));
}
