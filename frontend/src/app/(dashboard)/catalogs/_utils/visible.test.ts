import { describe, expect, it } from 'vitest';
import { visible } from './visible';

describe('visible', () => {
  it('writes out what a reader would not see', () => {
    expect(visible('rm\u200b -rf \u202e/tmp\u2069 #\u0007')).toBe(
      'rm<U+200B> -rf <U+202E>/tmp<U+2069> #<U+0007>',
    );
    expect(visible('a\u{e0041}b\r')).toBe('a<U+E0041>b<U+000D>');
  });

  it('leaves text of any language, tabs and line breaks alone', () => {
    const text = 'echo "Xin chào, 世界 🎉"\n\texit 2';
    expect(visible(text)).toBe(text);
  });
});
