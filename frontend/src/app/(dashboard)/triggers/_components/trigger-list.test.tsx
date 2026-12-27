import type { ComponentProps } from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, screen } from '@testing-library/react';
import { renderWithProviders as render } from '@keelgate/test-utils';

import { TriggerList } from './trigger-list';
import type { TriggerRow } from '../_types';
import { makeTrigger } from '../_types/fixtures';
import { mockViewport } from './viewport-test-support';

// The table is the desktop layout; the cards have their own describe below.
beforeEach(() => mockViewport(true));
afterEach(() => vi.restoreAllMocks());

function many(count: number): TriggerRow[] {
  return Array.from({ length: count }, (_, i) =>
    makeTrigger({ id: `t${i}`, name: `trigger-${String(i).padStart(2, '0')}` }),
  );
}

/** One place holds the default props, so a rerender can vary just one of them. */
function list(overrides: Partial<ComponentProps<typeof TriggerList>> = {}) {
  return (
    <TriggerList
      window="24h"
      triggers={[]}
      sourceName={(id) => id}
      onOpen={vi.fn()}
      onToggle={vi.fn()}
      canRunAgent={() => true}
      emptyMessage="No triggers yet"
      resetKey="all|"
      {...overrides}
    />
  );
}

describe('pagination', () => {
  it('shows one page of twelve by default, and counts the rest', () => {
    render(list({ triggers: many(30) }));
    expect(screen.getByText('trigger-00')).toBeTruthy();
    expect(screen.getByText('trigger-11')).toBeTruthy();
    expect(screen.queryByText('trigger-12')).toBeNull();
    expect(screen.getByText('1–12 of 30')).toBeTruthy();
  });

  it('pages forward and back', () => {
    render(list({ triggers: many(30) }));
    fireEvent.click(screen.getByRole('button', { name: 'Next page' }));

    expect(screen.getByText('trigger-12')).toBeTruthy();
    expect(screen.queryByText('trigger-00')).toBeNull();
    expect(screen.getByText('13–24 of 30')).toBeTruthy();

    fireEvent.click(screen.getByRole('button', { name: 'Previous page' }));
    expect(screen.getByText('trigger-00')).toBeTruthy();
  });

  it('stops at both ends', () => {
    render(list({ triggers: many(30) }));
    expect(screen.getByRole('button', { name: 'Previous page' }).hasAttribute('disabled')).toBe(
      true,
    );

    fireEvent.click(screen.getByRole('button', { name: 'Next page' }));
    fireEvent.click(screen.getByRole('button', { name: 'Next page' }));
    expect(screen.getByText('25–30 of 30')).toBeTruthy();
    expect(screen.getByRole('button', { name: 'Next page' }).hasAttribute('disabled')).toBe(true);
  });

  it('returns to page one when the filters change', () => {
    const view = render(list({ triggers: many(30) }));
    fireEvent.click(screen.getByRole('button', { name: 'Next page' }));
    expect(screen.getByText('13–24 of 30')).toBeTruthy();

    // A page index means nothing once the rows behind it were replaced.
    view.rerender(list({ triggers: many(30), resetKey: 'webhook|push' }));
    expect(screen.getByText('1–12 of 30')).toBeTruthy();
    expect(screen.getByText('trigger-00')).toBeTruthy();
  });

  it('does not resurrect the old page when the filters come back', () => {
    const view = render(list({ triggers: many(30) }));
    fireEvent.click(screen.getByRole('button', { name: 'Next page' }));
    expect(screen.getByText('13–24 of 30')).toBeTruthy();

    view.rerender(list({ triggers: many(30), resetKey: 'webhook|push' }));
    expect(screen.getByText('1–12 of 30')).toBeTruthy();

    // Back to the first filter: the reset was written back, so page 3 is gone
    // rather than waiting behind the old key.
    view.rerender(list({ triggers: many(30), resetKey: 'all|' }));
    expect(screen.getByText('1–12 of 30')).toBeTruthy();
    expect(screen.getByText('trigger-00')).toBeTruthy();
  });

  it('does not strand the viewer on a page the filter emptied', () => {
    const view = render(list({ triggers: many(30) }));
    fireEvent.click(screen.getByRole('button', { name: 'Next page' }));

    // Same filters, fewer rows: the page index is now out of range. The
    // DataTable resets to page 0 when rerendered with a new key (resetKey
    // change) or when internal pagination clamps the page. With only 3 rows
    // the pagination footer is hidden (single page) — verify the first row is
    // visible rather than checking the footer text.
    view.rerender(list({ triggers: many(3) }));
    expect(screen.getByText('trigger-00')).toBeTruthy();
  });

  it('repages when the page size changes', () => {
    render(list({ triggers: many(30) }));
    fireEvent.change(screen.getByLabelText('triggers per page'), { target: { value: '25' } });
    expect(screen.getByText('1–25 of 30')).toBeTruthy();
  });

  it('offers no footer when there is nothing to page', () => {
    render(list());
    expect(screen.queryByRole('button', { name: 'Next page' })).toBeNull();
    expect(screen.getByText('No triggers yet')).toBeTruthy();
  });
});

describe('state', () => {
  const fired = { ...makeTrigger().stats, lastFiredAt: '2026-07-28T00:00:00Z' };

  it('names each row by one state, in words', () => {
    render(
      list({
        triggers: [
          makeTrigger({ id: 'a', name: 'a-working', stats: fired }),
          makeTrigger({ id: 'b', name: 'b-new' }),
          makeTrigger({ id: 'c', name: 'c-off', enabled: false, stats: fired }),
          makeTrigger({ id: 'd', name: 'd-paused', autoPausedAt: '2026-07-28T00:00:00Z' }),
        ],
      }),
    );
    for (const word of ['Working', 'Never fired', 'Off', 'Paused after failures']) {
      expect(screen.getByText(word)).toBeTruthy();
    }
  });

  it('keeps a trigger working after a failure that a success followed, and counts it', () => {
    const recovered = {
      ...fired,
      failed: 4,
      buckets: [{ start: '', started: 1, failed: 4, other: 0 }],
    };
    render(list({ triggers: [makeTrigger({ stats: recovered })] }));
    expect(screen.getByText('Working')).toBeTruthy();
    expect(screen.getByText('4 failed')).toBeTruthy();
  });

  it('lists the triggers that need attention first, then by name', () => {
    render(
      list({
        triggers: [
          makeTrigger({ id: 'z', name: 'zeta', stats: fired }),
          makeTrigger({ id: 'a', name: 'alpha', stats: fired }),
          makeTrigger({ id: 'm', name: 'mid', consecutiveFailures: 2, stats: fired }),
        ],
      }),
    );
    const rows = screen.getAllByRole('row').slice(1);
    expect(rows.map((r) => r.getAttribute('aria-label'))).toEqual([
      'Open mid',
      'Open alpha',
      'Open zeta',
    ]);
  });

  it('lets a column sort replace that order', () => {
    render(
      list({
        triggers: [
          makeTrigger({ id: 'a', name: 'alpha' }),
          makeTrigger({ id: 'm', name: 'mid', consecutiveFailures: 2 }),
        ],
      }),
    );
    fireEvent.click(screen.getByRole('button', { name: 'Sort by Trigger' }));
    const rows = screen.getAllByRole('row').slice(1);
    expect(rows[0]?.getAttribute('aria-label')).toBe('Open alpha');
  });
});

describe('on an agent page', () => {
  it.each([true, false])(
    'leaves out the agent, which the page already names (wide: %s)',
    (wide) => {
      mockViewport(wide);
      render(list({ triggers: [makeTrigger()], hideAgent: true }));
      expect(screen.queryByText('coder')).toBeNull();
      expect(screen.queryByRole('columnheader', { name: 'Agent' })).toBeNull();
    },
  );
});

describe('filtered to nothing', () => {
  it('says that nothing matches and offers to clear the filters', () => {
    const onClearFilters = vi.fn();
    render(list({ filtered: true, onClearFilters }));
    expect(screen.getByText('No triggers match')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: 'Clear filters' }));
    expect(onClearFilters).toHaveBeenCalledOnce();
  });

  it('offers it on a phone too', () => {
    mockViewport(false);
    const onClearFilters = vi.fn();
    render(list({ filtered: true, onClearFilters }));
    expect(screen.getByText('No triggers match')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: 'Clear filters' }));
    expect(onClearFilters).toHaveBeenCalledOnce();
  });
});

describe('run authority', () => {
  const routed = makeTrigger({
    id: 'r1',
    name: 'routed',
    targetKind: 'routed',
    agentTypeId: '',
    routing: {
      candidates: ['at-a', 'at-b'],
      model: 'liquid/d1',
      confidence: 'balanced',
      fallbackAgentTypeId: null,
      joinRuns: true,
      joinKey: '',
    },
  });

  it('counts the agents of a routed trigger, and says in the tooltip what that is', () => {
    render(list({ triggers: [routed] }));
    expect(screen.getByText('2 agents')).toHaveAttribute('title', 'Routed among 2 agents');
  });

  it('lets a routed trigger be toggled only when every candidate can run', () => {
    const view = render(list({ triggers: [routed], canRunAgent: (id) => id === 'at-a' }));
    expect(screen.getByLabelText('Disable routed').hasAttribute('disabled')).toBe(true);

    view.rerender(list({ triggers: [routed], canRunAgent: () => true }));
    expect(screen.getByLabelText('Disable routed').hasAttribute('disabled')).toBe(false);
  });
});

describe('chat command triggers', () => {
  const chat = makeTrigger({
    id: 'c1',
    name: 'answer-mentions',
    sourceId: 'slack-src',
    eventType: 'mention',
  });
  const hook = makeTrigger({ id: 'w1', name: 'on-push', sourceId: 'gh-src', eventType: 'push' });
  const category = (id: string) => (id === 'slack-src' ? 'chat' : 'webhook') as 'chat' | 'webhook';

  it('shows the chat event by its label and a webhook event as its type', () => {
    render(list({ triggers: [chat, hook], sourceCategory: category }));
    expect(screen.getByText('Mention')).toBeTruthy();
    expect(screen.getByText('push')).toBeTruthy();
  });

  it('finds a chat command by the label it shows', () => {
    const dm = makeTrigger({
      id: 'c2',
      name: 'dm-helper',
      sourceId: 'slack-src',
      eventType: 'direct_message',
    });
    render(list({ triggers: [dm, hook], sourceCategory: category }));
    fireEvent.change(screen.getByPlaceholderText('Search triggers…'), {
      target: { value: 'direct message' },
    });
    expect(screen.getByText('dm-helper')).toBeTruthy();
    expect(screen.queryByText('on-push')).toBeNull();
  });

  it('reads every trigger as a webhook when the caller knows no categories', () => {
    render(list({ triggers: [chat] }));
    expect(screen.getByText('mention')).toBeTruthy();
  });
});

describe('source missing', () => {
  it('marks a webhook trigger whose source was deleted', () => {
    render(list({ triggers: [makeTrigger({ sourceId: '', sourceMissing: true })] }));
    expect(screen.getByText('Source deleted')).toBeTruthy();
    expect(screen.getByText('No source')).toBeTruthy();
  });
});

describe('managed in git', () => {
  it('marks a declared trigger and locks its switch', () => {
    render(list({ triggers: [makeTrigger({ declared: true })] }));
    expect(screen.getByText('Managed in git')).toBeTruthy();
    expect(screen.getByRole('switch')).toBeDisabled();
  });
});

describe('on a narrow screen', () => {
  beforeEach(() => mockViewport(false));

  const failing = makeTrigger({
    id: 'f1',
    name: 'nightly-sync',
    stats: { ...makeTrigger().stats, failed: 3, lastFiredAt: '2026-07-28T00:00:00Z' },
  });

  it('lists triggers as cards, not a table', () => {
    render(list({ triggers: many(3) }));
    expect(screen.queryByRole('table')).toBeNull();
    expect(screen.getByRole('button', { name: 'Open trigger-00' })).toBeTruthy();
    expect(screen.getByText('Showing 3 of 3 triggers')).toBeTruthy();
  });

  it('opens the trigger from its card', () => {
    const onOpen = vi.fn();
    render(list({ triggers: [failing], onOpen }));
    fireEvent.click(screen.getByRole('button', { name: 'Open nightly-sync' }));
    expect(onOpen).toHaveBeenCalledWith(expect.objectContaining({ id: 'f1' }));
  });

  it('puts the name and state first, then what it starts on and the agent', () => {
    render(list({ triggers: [{ ...failing, consecutiveFailures: 2 }] }));
    expect(screen.getByText('Failing')).toBeTruthy();
    expect(screen.getByText('push')).toBeTruthy();
    expect(screen.getByText('coder')).toBeTruthy();
    expect(screen.getByRole('switch', { name: 'Disable nightly-sync' })).toBeTruthy();
  });

  it('switches a trigger without opening it', () => {
    const onOpen = vi.fn();
    const onToggle = vi.fn();
    render(list({ triggers: [failing], onOpen, onToggle }));
    fireEvent.click(screen.getByRole('switch', { name: 'Disable nightly-sync' }));
    expect(onToggle).toHaveBeenCalledTimes(1);
    expect(onOpen).not.toHaveBeenCalled();
  });

  it('reveals ten at a time', () => {
    render(list({ triggers: many(25) }));
    expect(screen.getByText('trigger-09')).toBeTruthy();
    expect(screen.queryByText('trigger-10')).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: 'Show more' }));
    expect(screen.getByText('trigger-19')).toBeTruthy();
    expect(screen.getByText('Showing 20 of 25 triggers')).toBeTruthy();
  });

  it('searches the cards and says when nothing matches', () => {
    render(list({ triggers: many(3) }));
    fireEvent.change(screen.getByPlaceholderText('Search triggers…'), {
      target: { value: 'trigger-01' },
    });
    expect(screen.getByText('trigger-01')).toBeTruthy();
    expect(screen.queryByText('trigger-00')).toBeNull();
    fireEvent.change(screen.getByPlaceholderText('Search triggers…'), { target: { value: 'zzz' } });
    expect(screen.getByText('No matches')).toBeTruthy();
  });

  it('says so when there are no triggers', () => {
    render(list());
    expect(screen.getByText('No triggers yet')).toBeTruthy();
  });
});
