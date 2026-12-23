import { describe, expect, it } from 'vitest';
import { findTrigger, splice, splitMentions, type MentionFieldValue } from './mention-model';

// "Ask @code review now"
const VALUE: MentionFieldValue = {
  text: 'Ask @code review now',
  mentions: [{ id: 'skill:cr', label: 'code review', start: 4 }],
};

describe('splice', () => {
  it('moves the tags behind an edit and keeps those before it', () => {
    expect(splice(VALUE, 0, 0, 'Hi. ').value.mentions[0]!.start).toBe(8);
    expect(splice(VALUE, 20, 20, '!').value.mentions).toEqual(VALUE.mentions);
  });

  it('takes a whole tag when the range cuts into it', () => {
    const { value, caret } = splice(VALUE, 6, 8, '');
    expect(value).toEqual({ text: 'Ask  now', mentions: [] });
    expect(caret).toBe(4);
  });

  it('inserts a tag, with its place counted from the inserted text', () => {
    const { value } = splice({ text: 'Use @co', mentions: [] }, 4, 7, '@code ', [
      { id: 'skill:c', label: 'code', start: 0 },
    ]);
    expect(value).toEqual({
      text: 'Use @code ',
      mentions: [{ id: 'skill:c', label: 'code', start: 4 }],
    });
  });
});

describe('findTrigger', () => {
  const at = (text: string) => findTrigger({ text, mentions: [] }, text.length);

  it('finds the search after an "@" that opens a word', () => {
    expect(at('@')).toEqual({ at: 0, query: '' });
    expect(at('sửa @lỗi đăng nhập')).toEqual({ at: 4, query: 'lỗi đăng nhập' });
    expect(at('(@web')).toEqual({ at: 1, query: 'web' });
  });

  it('is none in an address, past two spaces, over a line or at a tag', () => {
    expect(at('dev@example')).toBeNull();
    expect(at('@ web')).toBeNull();
    expect(at('@web  app')).toBeNull();
    expect(at('@web\napp')).toBeNull();
    expect(at(`@${'a'.repeat(81)}`)).toBeNull();
    expect(findTrigger(VALUE, 10)).toBeNull();
  });
});

describe('splitMentions', () => {
  it('splits sent text at each "@label", the longer label first', () => {
    expect(splitMentions('@web and @web-app#2 done', ['web', 'web-app#2'])).toEqual([
      { label: 'web', index: 0 },
      ' and ',
      { label: 'web-app#2', index: 1 },
      ' done',
    ]);
    expect(splitMentions('mail@else', ['nobody'])).toEqual(['mail@else']);
  });
});
