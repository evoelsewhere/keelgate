import { describe, expect, it } from 'vitest';
import type { UseRunReturn } from '../_hooks/use-run';
import type { AgentElement, Turn } from '../_types';
import { isCalm } from './calm-run';

const first: Turn = { type: 'human', id: 'h-1', content: 'Hi', timestamp: '' };
const run = (elements: AgentElement[], over: Partial<UseRunReturn> = {}) =>
  ({
    turns: [first, { type: 'agent', id: 'a-1', timestamp: '', elements }],
    isStreaming: true,
    runState: 'active',
    liveActivity: { kind: 'writing' },
    reconnect: () => {},
    ...over,
  }) as unknown as UseRunReturn;
const say = (content: string): AgentElement => ({ kind: 'text', content });
const kept = say('Before.');

describe('isCalm', () => {
  it('passes over more words, and actions that are new each time', () => {
    expect(isCalm(run([kept, say('No')]), run([kept, say('Now')]))).toBe(true);
  });

  it.each<[string, UseRunReturn]>([
    ['another element', run([kept, say('No'), say('More')])],
    ['another kind of element', run([kept, { kind: 'thinking', content: 'No' }])],
    ['a change before the last element', run([say('Before!'), say('No')])],
    ['another state', run([kept, say('No')], { runState: 'idle' })],
    ['something else to do', run([kept, say('No')], { liveActivity: { kind: 'thinking' } })],
    ['the end of the turn', run([kept, say('Now.')], { isStreaming: false })],
  ])('notices %s', (_name, next) => {
    expect(isCalm(run([kept, say('No')]), next)).toBe(false);
  });

  it('settles on the last words of a turn that ended', () => {
    const ended = run([kept, say('Now.')], { isStreaming: false });
    expect(isCalm(ended, { ...ended, turns: [...ended.turns] })).toBe(true);
    expect(isCalm(ended, run([kept, say('Now!')], { isStreaming: false }))).toBe(false);
  });
});
