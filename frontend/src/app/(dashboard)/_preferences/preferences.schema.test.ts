/** Unit tests for the Skills favourites in the preferences document. */
import { describe, expect, it } from 'vitest';
import { mergeWithDefaults, PREFERENCE_DEFAULTS, serializeSparse } from './preferences.schema';

describe('skills.favouriteSkills', () => {
  it.each([
    [{ skills: { favouriteSkills: ['a:skills/pdf', '', 3] } }, ['a:skills/pdf']],
    [{ skills: { favouriteSkills: 'a:skills/pdf' } }, []],
    [{}, []],
  ])('reads %j as %j', (stored, expected) => {
    expect(mergeWithDefaults(stored).skills.favouriteSkills).toEqual(expected);
  });

  it('is left out of the saved document while empty', () => {
    expect(serializeSparse(PREFERENCE_DEFAULTS)).not.toHaveProperty('skills');
    expect(
      serializeSparse({ ...PREFERENCE_DEFAULTS, skills: { favouriteSkills: ['a:skills/pdf'] } }),
    ).toEqual({ skills: { favouriteSkills: ['a:skills/pdf'] } });
  });
});

describe('dashboard', () => {
  it('reads a missing section as the defaults, with no widgets chosen', () => {
    expect(mergeWithDefaults({}).dashboard).toEqual({
      period: '7d',
      preset: 'overview',
      widgets: null,
      toldOf: 0,
    });
  });

  it('drops widgets of the wrong shape and repeated ids', () => {
    expect(
      mergeWithDefaults({
        dashboard: {
          period: '1y',
          widgets: [
            { id: 'events', size: 'full' },
            { id: 'events' },
            'x',
            { id: 4 },
            { id: 'live' },
          ],
        },
      }).dashboard,
    ).toMatchObject({
      period: '7d',
      preset: 'overview',
      toldOf: 0,
      widgets: [
        { id: 'events', size: 'full' },
        { id: 'live', size: 'half' },
      ],
    });
  });

  it('is left out of the saved document while it holds the defaults', () => {
    expect(serializeSparse(PREFERENCE_DEFAULTS)).not.toHaveProperty('dashboard');
  });

  it('keeps an empty dashboard as a choice', () => {
    const saved = serializeSparse({
      ...PREFERENCE_DEFAULTS,
      dashboard: { ...PREFERENCE_DEFAULTS.dashboard, period: '30d', widgets: [] },
    });
    expect(saved).toEqual({ dashboard: { period: '30d', widgets: [] } });
    expect(mergeWithDefaults(saved).dashboard).toMatchObject({ period: '30d', widgets: [] });
  });

  it('keeps the preset and what the person was told of', () => {
    const dashboard = {
      ...PREFERENCE_DEFAULTS.dashboard,
      preset: 'operations' as const,
      toldOf: 1,
    };
    const saved = serializeSparse({ ...PREFERENCE_DEFAULTS, dashboard });
    expect(saved).toEqual({ dashboard: { preset: 'operations', toldOf: 1 } });
    expect(mergeWithDefaults(saved).dashboard).toEqual(dashboard);
    const bad = { dashboard: { preset: 'mine', toldOf: '1' } };
    expect(mergeWithDefaults(bad).dashboard).toEqual(PREFERENCE_DEFAULTS.dashboard);
  });
});

describe('sidebar', () => {
  it('reads a missing section as the defaults', () => {
    expect(mergeWithDefaults({}).sidebar).toEqual(PREFERENCE_DEFAULTS.sidebar);
  });

  it('keeps whether it is folded, and drops a value of the wrong shape', () => {
    expect(mergeWithDefaults({ sidebar: { collapsed: true } }).sidebar).toEqual({
      ...PREFERENCE_DEFAULTS.sidebar,
      collapsed: true,
    });
    expect(mergeWithDefaults({ sidebar: { collapsed: 'yes' } }).sidebar).toEqual(
      PREFERENCE_DEFAULTS.sidebar,
    );
  });

  it('reads a document of an earlier version, without what nothing uses any more', () => {
    const sidebar = { collapsed: true, groupOpen: { policy: true }, openBranches: ['skills'] };
    expect(mergeWithDefaults({ sidebar }).sidebar).toEqual({
      ...PREFERENCE_DEFAULTS.sidebar,
      collapsed: true,
    });
  });

  it('is left out of the saved document while it holds the defaults', () => {
    expect(serializeSparse(PREFERENCE_DEFAULTS)).not.toHaveProperty('sidebar');
  });

  it('saves only what differs', () => {
    expect(
      serializeSparse({
        ...PREFERENCE_DEFAULTS,
        sidebar: { ...PREFERENCE_DEFAULTS.sidebar, collapsed: true },
      }),
    ).toEqual({ sidebar: { collapsed: true } });
    expect(
      serializeSparse({
        ...PREFERENCE_DEFAULTS,
        sidebar: { ...PREFERENCE_DEFAULTS.sidebar, width: 300 },
      }),
    ).toEqual({ sidebar: { width: 300 } });
  });

  it('keeps the width within its limits', () => {
    for (const [width, want] of [
      [300.4, 300],
      [20, 200],
      [9000, 420],
      ['300', 240],
      [Number.NaN, 240],
    ] as const) {
      expect(mergeWithDefaults({ sidebar: { width } }).sidebar.width).toBe(want);
    }
  });
});

describe('runPanes', () => {
  it('reads widths within their limits, and the defaults for anything else', () => {
    expect(mergeWithDefaults({}).runPanes).toEqual({ runs: 248, details: 304 });
    expect(mergeWithDefaults({ runPanes: { runs: 90, details: 9000 } }).runPanes).toEqual({
      runs: 200,
      details: 440,
    });
    expect(mergeWithDefaults({ runPanes: { runs: '300' } }).runPanes.runs).toBe(248);
  });

  it('saves only a width that a person changed', () => {
    expect(serializeSparse(PREFERENCE_DEFAULTS)).not.toHaveProperty('runPanes');
    expect(
      serializeSparse({ ...PREFERENCE_DEFAULTS, runPanes: { runs: 300, details: 304 } }).runPanes,
    ).toEqual({ runs: 300 });
  });
});
