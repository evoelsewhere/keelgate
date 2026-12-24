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
    expect(mergeWithDefaults({}).dashboard).toEqual({ period: '7d', widgets: null });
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
    ).toEqual({
      period: '7d',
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
      dashboard: { period: '30d', widgets: [] },
    });
    expect(saved).toEqual({ dashboard: { period: '30d', widgets: [] } });
    expect(mergeWithDefaults(saved).dashboard).toEqual({ period: '30d', widgets: [] });
  });
});

describe('sidebar', () => {
  it('reads a missing section as the defaults', () => {
    expect(mergeWithDefaults({}).sidebar).toEqual(PREFERENCE_DEFAULTS.sidebar);
  });

  it('keeps a well-formed section', () => {
    const sidebar = {
      collapsed: true,
      groupOpen: { policy: true, 'control-plane': false },
      openBranches: ['integrations'],
    };
    expect(mergeWithDefaults({ sidebar }).sidebar).toEqual(sidebar);
  });

  it('drops values of the wrong shape and repeated ids', () => {
    expect(
      mergeWithDefaults({
        sidebar: {
          collapsed: 'yes',
          groupOpen: { a: true, b: 'yes', '': true, c: false },
          openBranches: ['x', 'x', '', 4],
        },
      }).sidebar,
    ).toEqual({ collapsed: false, groupOpen: { a: true, c: false }, openBranches: ['x'] });
    expect(mergeWithDefaults({ sidebar: { groupOpen: ['a'], openBranches: 'x' } }).sidebar).toEqual(
      PREFERENCE_DEFAULTS.sidebar,
    );
  });

  it('ignores the keys an earlier version saved', () => {
    expect(
      mergeWithDefaults({ sidebar: { groupOrder: ['a'], itemOrder: { a: ['b'] } } }).sidebar,
    ).toEqual(PREFERENCE_DEFAULTS.sidebar);
  });

  it('is left out of the saved document while it holds the defaults', () => {
    expect(serializeSparse(PREFERENCE_DEFAULTS)).not.toHaveProperty('sidebar');
  });

  it('saves only what differs', () => {
    expect(
      serializeSparse({
        ...PREFERENCE_DEFAULTS,
        sidebar: { ...PREFERENCE_DEFAULTS.sidebar, collapsed: true, groupOpen: { policy: true } },
      }),
    ).toEqual({ sidebar: { collapsed: true, groupOpen: { policy: true } } });
  });
});
