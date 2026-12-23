import { describe, expect, it } from 'vitest';
import { EMPTY_THEME, changedParts, editTheme, lineOf, readTheme } from './theme-document';

/** A colour as a theme writes it. The lint rule for colours reads literals. */
const hex = (digits: string) => `#${digits}`;

const ACCENT = '--hades-raw-accent-400';

describe('a theme document', () => {
  it('keeps comments, order and what the controls do not know', () => {
    const text = [
      '# ours',
      'keelgateVersion: "1.2.0"',
      'tokens:',
      '  --hades-raw-chart-1:',
      '    # the first series',
      `    dark: "${hex('abcdef')}"`,
      '  --next-release-token: { dark: x }',
      'slots:',
      '  font.sans: https://a.test/a.woff2',
      '',
    ].join('\n');
    const next = editTheme(
      text,
      [
        { path: ['tokens', ACCENT, 'dark'], value: hex('112233') },
        { path: ['slots', 'logo', 'dark'], value: 'https://a.test/a.svg' },
      ],
      '1.0.0',
    );
    for (const kept of ['# ours', '# the first series', '--next-release-token: { dark: x }']) {
      expect(next).toContain(kept);
    }
    expect(readTheme(next)).toMatchObject({
      tokens: { [ACCENT]: { dark: hex('112233') } },
      logo: { dark: 'https://a.test/a.svg' },
      fontSans: 'https://a.test/a.woff2',
    });
    const back = editTheme(
      next,
      [
        { path: ['tokens', ACCENT, 'dark'], value: null },
        { path: ['slots', 'logo'], value: null },
      ],
      '1.0.0',
    );
    expect(back).toBe(text);
  });

  it('starts with the release, and is nothing without an entry', () => {
    expect(editTheme('', [{ path: ['productName'], value: 'Acme' }], '1.4.0')).toBe(
      'keelgateVersion: "1.4.0"\nproductName: Acme\n',
    );
    expect(editTheme('', [{ path: ['slots', 'logo'], value: null }], '1.4.0')).toBe('');
  });

  it('is nothing again when the last entry goes, unless a comment is left', () => {
    const set = editTheme('', [{ path: ['productName'], value: 'Acme' }], '1.4.0');
    expect(editTheme(set, [{ path: ['productName'], value: null }], '1.4.0')).toBe('');
    const noted = editTheme(`# ours\n${set}`, [{ path: ['productName'], value: null }], '1.4.0');
    expect(noted).toBe('# ours\nkeelgateVersion: "1.4.0"\n');
  });

  it('fills a part that is there and empty, and a text of comments alone', () => {
    const edit = [{ path: ['tokens', ACCENT, 'dark'], value: hex('112233') }];
    const empty = editTheme('keelgateVersion: "1.0.0"\ntokens:\nslots:\n', edit, '1.0.0');
    expect(readTheme(empty)?.tokens[ACCENT]).toEqual({ dark: hex('112233') });
    const noted = editTheme('# ours\n', edit, '1.4.0');
    expect(noted).toMatch(/^# ours\n+keelgateVersion: "1.4.0"\n/);
    expect(readTheme(noted)?.tokens[ACCENT]).toEqual({ dark: hex('112233') });
  });

  it('changes one of two entries that share a value', () => {
    const text = `tokens:\n  ${ACCENT}: { dark: &a "${hex('111111')}", light: *a }\n`;
    const path = ['tokens', ACCENT, 'dark'];
    const changed = editTheme(text, [{ path, value: hex('222222') }], null);
    expect(readTheme(changed)?.tokens[ACCENT]).toEqual({
      dark: hex('222222'),
      light: hex('111111'),
    });
    const removed = editTheme(text, [{ path, value: null }], null);
    expect(readTheme(removed)?.tokens[ACCENT]).toEqual({ light: hex('111111') });
  });

  it('leaves a text it cannot read as it is', () => {
    expect(readTheme('a: [')).toBeNull();
    expect(editTheme('a: [', [{ path: ['productName'], value: 'x' }], null)).toBe('a: [');
    const list = 'tokens: [a]\n';
    expect(editTheme(list, [{ path: ['tokens', ACCENT, 'dark'], value: 'x' }], null)).toBe(list);
  });

  it('finds the line of a fault, also under a key with a dot', () => {
    const text = 'keelgateVersion: "1.0.0"\nslots:\n  font.sans: x\n  logo:\n    dark: y\n';
    expect(lineOf(text, 'slots.font.sans')).toBe(3);
    expect(lineOf(text, 'slots.logo.dark')).toBe(5);
    expect(lineOf(text, 'slots.logo.light')).toBe(4);
    expect(lineOf(text, '')).toBe(1);
    expect(lineOf('a: 1\nb: [\n', '')).toBeGreaterThan(1);
  });

  it('says in words what differs', () => {
    expect(changedParts(EMPTY_THEME, EMPTY_THEME)).toEqual([]);
    expect(
      changedParts(EMPTY_THEME, {
        productName: 'Acme',
        tokens: {
          [ACCENT]: { dark: 'a' },
          '--hades-raw-900': { dark: 'a' },
          '--hades-raw-radius-sm': { dark: 'a' },
          '--hades-raw-font-mono': { dark: 'a' },
        },
        logo: { dark: 'a' },
        favicon: {},
        fontSans: 'a',
      }),
    ).toEqual(['name', 'accent', 'greys', 'other tokens', 'logo', 'interface font', 'code font']);
  });
});
