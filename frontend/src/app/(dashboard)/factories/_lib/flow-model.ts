/**
 * What a factory's diagram shows, from what the console knows: its flow, the agents, the triggers and
 * what the runs recorded. Without a flow the steps are the agents, joined by the handovers that runs left.
 */

import type {
  AgentType,
  Factory,
  FactoryActivity,
  FactoryTicket,
  FlowStepKind,
} from '@keelgate/shared/api';
import type { IconName } from '@keelgate/hades';
import { PROVIDERS } from '../../triggers/_lib/providers';
import { runTargets, type TriggerRow } from '../../triggers/_types';
import type { FlowInput, LayoutEdge } from './flow-layout';
import { triggerHint } from './trigger-words';

export type NodeKind = 'trigger' | FlowStepKind;

export interface FlowAgent {
  /** Its name in the repository. */
  name: string;
  label: string;
  /** Null when the viewer may not see the agent, or it was not applied. */
  agent: AgentType | null;
}

export interface FlowTrigger {
  name: string;
  /** Null when the viewer may not see the trigger, or it was not applied. */
  trigger: TriggerRow | null;
}

/** Where a trigger comes from: a platform with its logo, or the clock. */
export interface FlowOrigin {
  name: string;
  icon: IconName;
}

export interface FlowNode {
  id: string;
  kind: NodeKind;
  title: string;
  description?: string;
  /** The lines under the title in the diagram. */
  lines: string[];
  lane: number;
  agents: FlowAgent[];
  /** What starts it, with the triggers of the starts that lead to it. */
  triggers: FlowTrigger[];
  /** Every trigger that starts it is turned off. */
  off: boolean;
  /** Of a start whose triggers all come from one place that is known. */
  origin?: FlowOrigin;
}

export interface FlowModel {
  lanes: string[];
  /** The starts, then the steps in the order of the work. */
  nodes: FlowNode[];
  edges: LayoutEdge[];
  /** Drawn from the triggers and the runs, since the factory has no flow. */
  observed: boolean;
}

export interface FactoryParts {
  /** Null while they are read, or when the viewer may not read them. */
  agents: AgentType[] | null;
  triggers: TriggerRow[] | null;
  /** The provider of each trigger source by its id. */
  providers?: ReadonlyMap<string, string>;
}

/** More agents than this at a step are counted and not named. */
const NAMED = 3;

export const isStart = (n: Pick<FlowNode, 'kind'>) => n.kind === 'trigger';

const allOff = (triggers: FlowTrigger[]) =>
  triggers.length > 0 && triggers.every((t) => t.trigger !== null && !t.trigger.enabled);

function resolver(factory: Factory, parts: FactoryParts) {
  const idOf = (kind: 'agents' | 'triggers', name: string) =>
    factory[kind].find((m) => m.name === name)?.id;
  const agent = (name: string): FlowAgent => {
    const id = idOf('agents', name);
    const found = (id && parts.agents?.find((a) => a.id === id)) || null;
    return { name, label: found?.name ?? name, agent: found };
  };
  const trigger = (name: string): FlowTrigger => {
    const id = idOf('triggers', name);
    return { name, trigger: (id && parts.triggers?.find((t) => t.id === id)) || null };
  };
  return { agent, trigger };
}

function agentLines(agents: FlowAgent[], triggers: FlowTrigger[]): string[] {
  if (agents.length <= NAMED) return agents.map((a) => a.label);
  const routed = triggers.some((t) => t.trigger?.routing);
  return [routed ? 'a model chooses' : `${agents.length} agents`];
}

/** A node for triggers that keelgate.yml gives no name: that of the only one, or how many there are. */
function unnamedStart(id: string, triggers: FlowTrigger[], line?: string): FlowNode {
  const off = allOff(triggers);
  const hints = triggers.flatMap((t) => (t.trigger ? [triggerHint(t.trigger)] : []));
  return {
    id,
    kind: 'trigger',
    title: triggers.length === 1 ? triggers[0]!.name : `${triggers.length} triggers`,
    lines: off ? ['off'] : line ? [line] : [...new Set(hints)].slice(0, 2),
    lane: -1,
    agents: [],
    triggers,
    off,
  };
}

const withOff = (lines: string[], off: boolean) => (off ? [...lines, 'off'] : lines);

function declaredFlow(factory: Factory, parts: FactoryParts): FlowModel {
  const flow = factory.flow!;
  const find = resolver(factory, parts);
  const lanes = flow.lanes?.length ? flow.lanes : [''];
  const edges: LayoutEdge[] = [];
  const starts = (flow.starts ?? []).map((s, i): FlowNode => {
    const id = `start:${i}`;
    for (const l of s.next)
      edges.push({ id: `${id}>${l.step}`, from: id, to: l.step, kind: 'start', note: l.note });
    const triggers = s.triggers.map(find.trigger);
    const off = allOff(triggers);
    return {
      id,
      kind: 'trigger',
      title: s.title,
      // The diagram has one line for it, and that it is off matters more.
      lines: off ? ['off'] : s.note ? [s.note] : [],
      ...(s.note && { description: s.note }),
      lane: -1,
      agents: [],
      triggers,
      off,
    };
  });
  const steps = flow.steps.map((s): FlowNode => {
    for (const l of s.next ?? [])
      edges.push({ id: `${s.id}>${l.step}`, from: s.id, to: l.step, kind: 'next', note: l.note });
    if (s.returnsTo) {
      const { step, note } = s.returnsTo;
      edges.push({ id: `${s.id}<${step}`, from: s.id, to: step, kind: 'back', note });
    }
    const agents = (s.agents ?? []).map(find.agent);
    const outside = (flow.starts ?? []).flatMap((start) =>
      start.next.some((l) => l.step === s.id) ? start.triggers : [],
    );
    const own = s.triggers ?? [];
    const triggers = [...own, ...outside].map(find.trigger);
    const follows = flow.steps.some((o) => o.next?.some((l) => l.step === s.id));
    // Without triggers of its own, the step before starts it in a way that is not known here.
    const off = allOff(triggers) && (own.length > 0 || !follows);
    // What starts a step that nothing leads to comes from outside, also when the author did not name it.
    if (own.length > 0 && !follows && outside.length === 0) {
      const id = `start:${s.id}`;
      starts.push(unnamedStart(id, own.map(find.trigger)));
      edges.push({ id: `${id}>${s.id}`, from: id, to: s.id, kind: 'start' });
    }
    return {
      id: s.id,
      kind: s.kind,
      title: s.title,
      ...(s.description && { description: s.description }),
      lines: withOff(s.kind === 'person' ? ['by hand'] : agentLines(agents, triggers), off),
      lane: Math.max(0, lanes.indexOf(s.lane ?? '')),
      agents,
      triggers,
      off,
    };
  });
  return { lanes, nodes: [...starts, ...steps], edges, observed: false };
}

/** The handovers as a way forward and returns: the ones seen most often go forward, as long as that makes no circle. */
function orderHandovers(names: string[], handovers: FactoryActivity['handovers']) {
  const next = new Map<string, string[]>();
  const reaches = (from: string, to: string): boolean =>
    from === to || (next.get(from) ?? []).some((n) => reaches(n, to));
  const edges: LayoutEdge[] = [];
  for (const { from, to } of [...handovers].sort((a, b) => b.runs - a.runs)) {
    if (!names.includes(from) || !names.includes(to)) continue;
    const back = reaches(to, from);
    if (!back) next.set(from, [...(next.get(from) ?? []), to]);
    edges.push({ id: `${from}${back ? '<' : '>'}${to}`, from, to, kind: back ? 'back' : 'next' });
  }
  const joined = new Set(edges.flatMap((e) => [e.from, e.to]));
  const depth = (name: string): number =>
    Math.max(
      0,
      ...edges.filter((e) => e.kind === 'next' && e.to === name).map((e) => depth(e.from) + 1),
    );
  // Agents that never handed anything over come last, in the order of the repository.
  const order = names
    .map((name, i) => ({ name, i, at: joined.has(name) ? depth(name) : Infinity }))
    .sort((a, b) => (a.at === b.at ? 0 : a.at - b.at) || a.i - b.i)
    .map((n) => n.name);
  return { edges, order };
}

function observedFlow(
  factory: Factory,
  parts: FactoryParts,
  activity: FactoryActivity | null,
): FlowModel {
  const find = resolver(factory, parts);
  const names = factory.agents.map((a) => a.name);
  const nameOf = new Map(factory.agents.map((a) => [a.id, a.name]));
  const { edges, order } = orderHandovers(names, activity?.handovers ?? []);

  // Triggers that start the same agents share a node.
  const groups = new Map<string, { targets: string[]; triggers: FlowTrigger[] }>();
  for (const { name } of factory.triggers) {
    const found = find.trigger(name);
    if (!found.trigger) continue;
    const targets = runTargets(found.trigger)
      .flatMap((id) => nameOf.get(id) ?? [])
      .sort();
    const group = groups.get(targets.join()) ?? { targets, triggers: [] };
    group.triggers.push(found);
    groups.set(targets.join(), group);
  }
  // What starts an agent alone that another one hands over to is how that is done, and is told at the step.
  const reached = new Set(edges.flatMap((e) => (e.kind === 'next' ? [e.to] : [])));
  const drawn = [...groups.values()].filter(
    (g) => g.targets.length !== 1 || !reached.has(g.targets[0]!),
  );
  const starts = drawn.map(({ targets, triggers }, i): FlowNode => {
    const id = `start:${i}`;
    // A choice among many has no lines, which would lead nearly everywhere.
    const many = targets.length > NAMED;
    if (!many) {
      for (const to of targets) edges.push({ id: `${id}>${to}`, from: id, to, kind: 'start' });
    }
    return unnamedStart(id, triggers, many ? `one of ${targets.length} agents` : undefined);
  });
  const steps = order.map((name): FlowNode => {
    const agent = find.agent(name);
    const triggers = [...groups.values()]
      .filter((g) => g.targets.includes(name))
      .flatMap((g) => g.triggers);
    const off = allOff(triggers);
    const model = agent.agent?.model_id?.split('/').at(-1);
    return {
      id: name,
      kind: 'work',
      title: agent.label,
      ...(agent.agent?.description && { description: agent.agent.description }),
      lines: withOff(model ? [model] : [], off),
      lane: 0,
      agents: [agent],
      triggers,
      off,
    };
  });
  return { lanes: [''], nodes: [...starts, ...steps], edges, observed: true };
}

function originOf(trigger: TriggerRow | null, providers: FactoryParts['providers']) {
  if (trigger?.kind === 'scheduled') return { name: 'Schedule', icon: 'clock' } as const;
  if (trigger?.kind !== 'webhook') return null;
  const provider = PROVIDERS.find((p) => p.id === providers?.get(trigger.sourceId));
  return provider?.icon ? { name: provider.name, icon: provider.icon } : null;
}

/** Adds where a start comes from, when that is one place for all of its triggers. */
function withOrigin(node: FlowNode, providers: FactoryParts['providers']): FlowNode {
  if (!isStart(node)) return node;
  const [first, ...rest] = node.triggers.map((t) => originOf(t.trigger, providers));
  const one = first && rest.every((o) => o?.name === first.name);
  return one ? { ...node, origin: first } : node;
}

export function flowModel(
  factory: Factory,
  parts: FactoryParts,
  activity: FactoryActivity | null,
): FlowModel {
  const model = factory.flow
    ? declaredFlow(factory, parts)
    : observedFlow(factory, parts, activity);
  return { ...model, nodes: model.nodes.map((n) => withOrigin(n, parts.providers)) };
}

export function layoutInput({ lanes, nodes, edges }: FlowModel): FlowInput {
  // Only what the drawing depends on, so that it stays the same while the figures of a trigger change.
  const drawn = ({ id, title, lines, lane }: FlowNode) => ({ id, title, lines, lane });
  return {
    lanes,
    starts: nodes.filter(isStart).map(drawn),
    steps: nodes.filter((n) => !isStart(n)).map(drawn),
    edges,
  };
}

/** The steps a ticket went through, one for each stay. Runs whose step is not known are left out. */
export function wayOf(ticket: Pick<FactoryTicket, 'path'>): string[] {
  const way: string[] = [];
  for (const { step } of ticket.path) if (step && way.at(-1) !== step) way.push(step);
  return way;
}

/** The lines of the diagram that a ticket took: those between two stays that follow each other. */
export function edgesOfWay(model: FlowModel, way: string[]): Set<string> {
  const out = new Set<string>();
  way.slice(1).forEach((to, i) => {
    const edge = model.edges.find((e) => e.from === way[i] && e.to === to);
    if (edge) out.add(edge.id);
  });
  return out;
}

/** The lines on which tickets came to the step they are at. How a ticket reached its first step is not recorded. */
export const arrivals = (model: FlowModel, tickets: Pick<FactoryTicket, 'path'>[]): Set<string> =>
  new Set(tickets.flatMap((t) => [...edgesOfWay(model, wayOf(t).slice(-2))]));

/** What follows a step, for the panel, the list and screen readers. */
export function followers(model: FlowModel, id: string) {
  const title = (node: string) => model.nodes.find((n) => n.id === node)?.title ?? node;
  return model.edges
    .filter((e) => e.from === id)
    .map((e) => ({ id: e.to, title: title(e.to), back: e.kind === 'back', note: e.note }));
}
