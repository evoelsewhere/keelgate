/** Whether anything but the words being written changed in a run, so what does not show them can stay. */
import type { UseRunReturn } from '../_hooks/use-run';
import type { AgentElement, LiveActivity, Turn } from '../_types';

const GROWS = new Set<AgentElement['kind']>(['text', 'thinking']);

/** The same turns, but for more words in the last element of the last one. */
function sameTurns(a: Turn[], b: Turn[]): boolean {
  if (a.length !== b.length) return false;
  const last = a.length - 1;
  return a.every((turn, i) => {
    const other = b[i]!;
    if (turn === other) return true;
    if (i !== last || turn.type !== 'agent' || other.type !== 'agent') return false;
    const { elements } = turn;
    return (
      turn.id === other.id &&
      turn.timestamp === other.timestamp &&
      elements.length === other.elements.length &&
      elements.every((el, at) => {
        const next = other.elements[at]!;
        return (
          el === next || (at === elements.length - 1 && el.kind === next.kind && GROWS.has(el.kind))
        );
      })
    );
  });
}

function sameActivity(a: LiveActivity | null, b: LiveActivity | null): boolean {
  if (a === null || b === null) return a === b;
  const x = Object.entries(a);
  return (
    x.length === Object.keys(b).length &&
    x.every(([key, value]) => value === (b as Record<string, unknown>)[key])
  );
}

/** The actions are left out: they are new each time and do the same. */
export function isCalm(a: UseRunReturn, b: UseRunReturn): boolean {
  if (a.isStreaming !== b.isStreaming) return false;
  // The words of a turn that has just ended are its last ones, so they count.
  return (Object.keys(b) as (keyof UseRunReturn)[]).every((key) => {
    if (typeof b[key] === 'function') return true;
    if (key === 'turns') return b.isStreaming ? sameTurns(a.turns, b.turns) : sameList(a, b);
    if (key === 'liveActivity') return sameActivity(a.liveActivity, b.liveActivity);
    return a[key] === b[key];
  });
}

const sameList = (a: UseRunReturn, b: UseRunReturn) =>
  a.turns.length === b.turns.length && a.turns.every((turn, i) => turn === b.turns[i]);
