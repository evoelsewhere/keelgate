import { describe, expect, it } from 'vitest';
import {
  NEWEST_SET,
  PRESETS,
  WIDGETS,
  addWidget,
  availableWidgets,
  moveWidget,
  presetWidgets,
  removeWidget,
  resizeWidget,
  shownWidgets,
  triggerWindow,
  untoldWidgets,
  usageDays,
} from './widgets';
import type { PlacedWidget } from '../../_preferences/preferences.schema';

const placed = (...ids: string[]): PlacedWidget[] => ids.map((id) => ({ id, size: 'half' }));
const ids = (list: { id: string }[]) => list.map((w) => w.id);

describe('widgets', () => {
  it('uses every id once', () => {
    expect(new Set(ids([...WIDGETS])).size).toBe(WIDGETS.length);
  });

  it('shows only what the scopes cover, and drops ids it does not know', () => {
    const list = placed('events', 'gone', 'live', 'spend');
    expect(shownWidgets(list, []).map((w) => w.info.id)).toEqual(['live']);
    expect(shownWidgets(list, ['events:read']).map((w) => w.info.id)).toEqual(['events', 'live']);
  });

  it('shows spend to a person who may read the usage of one agent', () => {
    expect(shownWidgets(placed('spend'), ['agents:usage:coder:read'])).toHaveLength(1);
  });

  it('gives a person with no scopes a default dashboard that is not empty', () => {
    expect(shownWidgets(presetWidgets('overview'), []).map((w) => w.info.id)).toEqual([
      'overview',
      'attention',
      'live',
      'run-trend',
      'queue',
      'recent',
      'results',
    ]);
  });

  it('places each widget of a preset once, at its own size', () => {
    for (const { value } of PRESETS) {
      const placed = presetWidgets(value);
      expect(new Set(ids(placed)).size).toBe(placed.length);
      for (const { id, size } of placed) expect(WIDGETS.find((w) => w.id === id)?.size).toBe(size);
    }
  });

  it('has everything of before in the overview, in its order', () => {
    const before = ['overview', 'attention', 'live', 'spend', 'spend-agents', 'recent'];
    before.push('results', 'triggers', 'events');
    expect(ids(presetWidgets('overview')).filter((id) => before.includes(id))).toEqual(before);
  });

  it('puts health, queue, capacity and failures first for operators', () => {
    expect(ids(presetWidgets('operations')).slice(0, 5)).toEqual([
      'overview',
      'queue',
      'capacity',
      'run-trend',
      'failures',
    ]);
  });

  it('tells of new widgets the scopes cover, that are not placed, and once', () => {
    const told = ids(untoldWidgets(placed('live', 'queue'), 0, []));
    expect(told).toEqual(['run-trend', 'failures', 'agent-health']);
    expect(ids(untoldWidgets(placed('live'), 0, ['platform:settings:read']))).toContain('services');
    expect(untoldWidgets(placed('live'), NEWEST_SET, [])).toEqual([]);
  });

  it('offers what is not placed and what the scopes cover', () => {
    const offered = ids(availableWidgets(placed('live'), []));
    expect(offered).toContain('my-usage');
    expect(offered).not.toContain('live');
    expect(offered).not.toContain('events');
  });

  it('moves a widget up and down, past ones that are hidden', () => {
    expect(ids(moveWidget(placed('a', 'b', 'c'), 'c', 'a'))).toEqual(['c', 'a', 'b']);
    expect(ids(moveWidget(placed('a', 'b', 'c'), 'a', 'c'))).toEqual(['b', 'c', 'a']);
    expect(ids(moveWidget(placed('a', 'b'), 'a', 'x'))).toEqual(['a', 'b']);
  });

  it('adds once, removes and resizes', () => {
    expect(addWidget(placed('live'), 'overview')).toEqual([
      { id: 'live', size: 'half' },
      { id: 'overview', size: 'full' },
    ]);
    expect(addWidget(placed('live'), 'live')).toHaveLength(1);
    expect(ids(removeWidget(placed('a', 'b'), 'a'))).toEqual(['b']);
    expect(resizeWidget(placed('a'), 'a')).toEqual([{ id: 'a', size: 'full' }]);
  });

  it('covers a period with the nearest window an API has', () => {
    expect([triggerWindow('24h'), triggerWindow('90d')]).toEqual(['24h', '7d']);
    expect([usageDays('24h'), usageDays('30d'), usageDays('90d')]).toEqual([7, 30, 90]);
  });
});
