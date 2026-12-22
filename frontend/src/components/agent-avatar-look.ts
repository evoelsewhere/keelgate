/**
 * @tier 2 — keelgate-domain-aware: agent slugs, run states and agent states. What an agent's avatar
 * looks like and how it holds itself. Used by: AgentAvatar and the pages that place one.
 */
import type { AgentTypeState, RunState } from '@keelgate/shared/api';
import stills from './agent-avatar-stills.json';

/** An example shape of `open-bot-avatar`; `scripts/agent-avatar-stills.ts` lists them. */
export type AgentAvatarShape = keyof typeof stills;

const SHAPES = Object.keys(stills) as AgentAvatarShape[];

/** The Hades avatar tokens, written out in full so Tailwind sees and emits each one. */
const COLORS = [
  '--color-avatar-1',
  '--color-avatar-2',
  '--color-avatar-3',
  '--color-avatar-4',
  '--color-avatar-5',
  '--color-avatar-6',
] as const;

export interface AgentAvatarLook {
  shape: AgentAvatarShape;
  /** The custom property that holds the body colour. */
  color: (typeof COLORS)[number];
}

/** FNV-1a, with a final mix so slugs that differ in one letter land far apart. */
function hash(text: string): number {
  let h = 0x811c9dc5;
  for (let i = 0; i < text.length; i += 1) h = Math.imul(h ^ text.charCodeAt(i), 0x01000193);
  h = Math.imul(h ^ (h >>> 16), 0x85ebca6b);
  h = Math.imul(h ^ (h >>> 13), 0xc2b2ae35);
  return (h ^ (h >>> 16)) >>> 0;
}

/**
 * The avatar an agent gets, from its slug alone: the same agent is the same avatar on every page. A
 * choice stored on the agent would replace the derivation here and nowhere else.
 */
export function agentAvatarLook(slug: string): AgentAvatarLook {
  const n = hash(slug) % (SHAPES.length * COLORS.length);
  return { shape: SHAPES[n % SHAPES.length]!, color: COLORS[Math.floor(n / SHAPES.length)]! };
}

/** What an avatar can be shown doing: the states of `open-bot-avatar`. */
export type AgentAvatarState = 'idle' | 'thinking' | 'working' | 'waiting' | 'blocked' | 'done';

/** How an agent holds itself in each state of a run. */
export const RUN_AVATAR_STATE: Record<RunState, AgentAvatarState> = {
  pending: 'idle',
  starting: 'thinking',
  active: 'working',
  completing: 'working',
  // An idle run waits for a person's message.
  idle: 'waiting',
  completed: 'done',
  failed: 'blocked',
  budget_exhausted: 'blocked',
  terminated: 'idle',
};

/** How an agent holds itself in each state of its own, when no run says more. */
export const AGENT_AVATAR_STATE: Record<AgentTypeState, AgentAvatarState> = {
  provisioning: 'thinking',
  active: 'idle',
  deleting: 'idle',
};

/** The states in which something is happening, so the avatar may move without being pointed at. */
export const isAgentBusy = (state: AgentAvatarState) => state === 'working' || state === 'thinking';
