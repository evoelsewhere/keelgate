import { describe, expect, it } from 'vitest';
import {
  DOCS_READ,
  draftPlugin,
  draftSkill,
  marketplaceDraft,
} from '../_components/source-story-fixtures';
import {
  chosenPlugins,
  duplicateNames,
  externalCount,
  selectionProblem,
  toggleSkill,
  WHOLE,
} from './selection';

const PDF = 'plugins/docs/skills/pdf';
const XLSX = 'plugins/docs/skills/xlsx';

describe('toggleSkill', () => {
  it('turns single skills into the whole plugin once every importable one is chosen', () => {
    const one = toggleSkill(DOCS_READ, undefined, PDF);
    expect(one).toEqual({ whole: false, skills: [PDF] });
    expect(toggleSkill(DOCS_READ, one, XLSX)).toEqual(WHOLE);
    expect(toggleSkill(DOCS_READ, one, PDF)).toBeUndefined();
    expect(toggleSkill(DOCS_READ, WHOLE, PDF)).toEqual({ whole: false, skills: [XLSX] });
  });
});

describe('chosenPlugins', () => {
  const draft = marketplaceDraft({
    plugins: [DOCS_READ, draftPlugin({ name: 'other', read: true, skills: [draftSkill()] })],
  });

  it('names a whole plugin, its missing bundle and single skills', () => {
    expect(
      chosenPlugins(draft, {
        docs: { whole: false, skills: [PDF] },
        other: { whole: true, bundle: false },
      }),
    ).toEqual([
      { name: 'docs', skills: [PDF] },
      { name: 'other', bundle: false },
    ]);
    expect(chosenPlugins(draft, { docs: WHOLE })).toEqual([{ name: 'docs' }]);
  });

  it('finds names two chosen skills share', () => {
    expect(duplicateNames(draft, { docs: WHOLE, other: WHOLE })).toEqual(['pdf']);
  });
});

describe('selectionProblem', () => {
  it('waits for unread plugins and counts those of other repositories', () => {
    const draft = marketplaceDraft();
    expect(selectionProblem(draft, {})).toBe('Choose a plugin or a skill.');
    expect(selectionProblem(draft, { docs: WHOLE })).toBe('Chosen plugins are still being read.');
    expect(externalCount(draft, { docs: WHOLE, 'design-system': WHOLE })).toBe(1);

    const external = Array.from({ length: 21 }, (_, i) =>
      draftPlugin({ name: `p${i}`, repository: `x/r${i}`, read: true, skills: [draftSkill()] }),
    );
    const many = Object.fromEntries(external.map((p) => [p.name, WHOLE]));
    expect(selectionProblem(marketplaceDraft({ plugins: external }), many)).toBe(
      'One import takes up to 20 plugins from other repositories.',
    );
  });
});
