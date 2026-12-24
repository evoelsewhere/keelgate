import { describe, expect, it } from 'vitest';
import {
  DEFAULT_WIDGETS,
  WIDGETS,
  addWidget,
  availableWidgets,
  moveWidget,
  removeWidget,
  resizeWidget,
  shownWidgets,
  triggerWindow,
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
    expect(shownWidgets(DEFAULT_WIDGETS, []).map((w) => w.info.id)).toEqual([
      'overview',
      'attention',
      'live',
      'recent',
      'results',
    ]);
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
