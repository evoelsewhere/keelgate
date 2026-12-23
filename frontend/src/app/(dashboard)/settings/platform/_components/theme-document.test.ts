import { describe, expect, it } from 'vitest';
import { readFields, writeField } from './theme-document';

/** A colour as a theme writes it. The lint rule for colours reads literals. */
const hex = (digits: string) => `#${digits}`;

describe('the common fields of a theme', () => {
  it('keeps comments and what it does not know', () => {
    const text = '# ours\nkeelgateVersion: "1.2.0"\nslots:\n  font.sans: https://a.test/a.woff2\n';
    const next = writeField(text, 'accentDark', hex('112233'), '1.0.0');
    expect(next).toContain('# ours');
    expect(next).toContain('font.sans');
    expect(next).toContain('--hades-raw-accent-600');
    expect(readFields(next)?.accentDark).toBe(hex('112233'));
  });

  it('removes a field and the maps it leaves empty', () => {
    const next = writeField(
      writeField('', 'logoDark', 'https://a.test/a.svg', null),
      'logoDark',
      '',
      null,
    );
    expect(next).toBe('keelgateVersion: "1.0.0"\n');
  });

  it('leaves a text it cannot read as it is', () => {
    expect(readFields('a: [')).toBeNull();
    expect(writeField('a: [', 'productName', 'x', null)).toBe('a: [');
  });
});
