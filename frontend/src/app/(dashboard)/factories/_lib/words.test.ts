import { describe, expect, it } from 'vitest';
import type { RunState } from '@keelgate/shared/api';
import { toTriggerRow } from '../../triggers/_types';
import { makeTrigger } from '../../triggers/_types/fixtures';
import {
  ALERT_DESK,
  BROKEN,
  DESK,
  DESK_TRIGGERS,
  SUPPORT,
  ticketOf,
} from '../_components/factories-mock-data';
import {
  factoryState,
  factoryTriggers,
  isMoving,
  placeWords,
  ticketName,
  ticketRef,
} from './factory-words';
import { flowModel } from './flow-model';
import { errorLines } from './repository-import';
import { triggerWords } from './trigger-words';

const said = (t: Parameters<typeof triggerWords>[0]) => {
  const { text, value } = triggerWords(t);
  return value ? `${text} [${value}]` : text;
};

describe('triggerWords', () => {
  it('says what the triggers of the example wait for', () => {
    const words = Object.fromEntries(
      DESK_TRIGGERS.map((t) => [t.name, said(toTriggerRow(t))] as const),
    );
    expect(words).toMatchObject({
      'desk-assigned': 'An issue is assigned to [desk-bot]',
      'desk-new': 'An issue is opened',
      'desk-review-asked': 'A pull request asks for a review by [desk-bot]',
      'desk-build-check': 'A pull request gets the label [stage:build-check]',
      'desk-comment': 'A comment contains [@desk-bot]',
      'desk-heartbeat': 'On the schedule [0 8-22 * * * Europe/Berlin]',
    });
  });

  it('names the event where it has no words for it', () => {
    expect(said(makeTrigger({ eventType: 'deployment_status' }))).toBe(
      'The event [deployment_status]',
    );
    expect(
      said(makeTrigger({ eventType: 'issues', matchCondition: { action: ['pinned', 'opened'] } })),
    ).toBe('The event [issues pinned or opened]');
    // A label is not the only way to that event.
    expect(
      said(
        makeTrigger({
          eventType: 'issues',
          matchCondition: { action: ['labeled', 'opened'], 'label.name': ['bug'] },
        }),
      ),
    ).toBe('The event [issues labeled or opened]');
    expect(said(makeTrigger({ kind: 'manual' }))).toBe('Somebody starts it');
    expect(said(makeTrigger({ kind: 'event', eventType: 'agents.run.failed' }))).toBe(
      'The event [agents.run.failed]',
    );
  });
});

describe('factoryState', () => {
  const triggers = DESK_TRIGGERS.map(toTriggerRow);
  const off = triggers.map((t) => ({ ...t, enabled: false }));

  it('gives the most urgent of its states', () => {
    expect(factoryState(BROKEN, off).text).toBe('Not synced');
    expect(factoryState(ALERT_DESK, off).text).toBe('2 of 4 not applied');
    expect(factoryState({ ...DESK, import: { ...DESK.import!, settled: false } }, off).text).toBe(
      'Applying the changes',
    );
    expect(factoryState(DESK, off).text).toBe('Turned off');
    expect(factoryState(DESK, triggers).text).toBe('In step');
    // One of the console has no repository to be in step with.
    expect(factoryState(SUPPORT, []).text).toBe('Ready');
    expect(factoryState({ ...SUPPORT, agents: [] }, [])).toEqual({ text: 'Empty', tone: 'idle' });
    // Without a trigger to see, nothing is said about them.
    expect(factoryState(DESK, factoryTriggers(DESK, null)).text).toBe('In step');
  });
});

describe('placeWords', () => {
  const model = flowModel(DESK, { agents: null, triggers: null }, null);
  const words = (state: RunState, group: 'waiting' | 'working' | 'resting', step = 'review') => {
    const t = ticketOf(8, 'A title', group, [[step, 'product-owner', state, 90]]);
    const { text, since } = placeWords(t, model, Date.now());
    return `${text}, ${since}`;
  };

  it('says what the last run shows, and nothing of its result', () => {
    expect(words('active', 'working')).toBe('Review, 1h');
    expect(words('pending', 'working')).toBe('Queued for Review, 1h');
    expect(words('idle', 'waiting')).toBe('Review waits for a reply, 1h');
    expect(words('idle', 'resting')).toBe('Last at Review, still open, 1h');
    expect(words('completed', 'resting')).toBe('Last at Review, ended, 1h ago');
    expect(words('failed', 'resting')).toBe('Last at Review, failed, 1h ago');
    expect(words('budget_exhausted', 'resting')).toBe('Last at Review, out of budget, 1h ago');
    expect(words('completed', 'resting', '')).toBe('Last at Product owner, ended, 1h ago');
  });
});

describe('isMoving', () => {
  it.each([
    ['active', 'working', true],
    ['starting', 'working', true],
    ['pending', 'working', false],
    ['idle', 'waiting', false],
    ['completed', 'resting', false],
  ] as const)('of a run that is %s in the group %s is %s', (state, group, moves) => {
    expect(isMoving(ticketOf(8, 'A title', group, [['qa', 'qa', state, 1]]))).toBe(moves);
  });
});

describe('ticketName', () => {
  it('is the number, or the title of what is no issue', () => {
    const named = ticketOf(8, 'A title', 'resting', [['qa', 'qa', 'completed', 1]]);
    expect([ticketName(named), ticketRef(named)]).toEqual(['PR #8', '#8']);
    expect(ticketName({ objects: [], title: '' })).toBe('Ticket');
    const [object] = named.objects;
    expect(
      ticketName({ title: '', objects: [{ ...object!, kind: 'issue', label: 'OPS-12' }] }),
    ).toBe('OPS-12');
  });
});

describe('errorLines', () => {
  it('gives each problem a line and leaves out what the page says already', () => {
    expect(
      errorLines('the repository cannot be imported: keelgate.yml: a\nkeelgate.yml: b'),
    ).toEqual(['keelgate.yml: a', 'keelgate.yml: b']);
    expect(errorLines('the branch does not exist')).toEqual(['The branch does not exist']);
  });
});
