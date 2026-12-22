import { describe, expect, it } from 'vitest';
import { settlePieces } from './settle-pieces';

describe('settlePieces', () => {
  it.each([
    ['adds text that was not streamed', [], 'Done.', 0, null],
    ['keeps complete text', ['Done.'], 'Done.', 0, ['Done.']],
    [
      'completes text whose end was lost',
      ['The answer'],
      'The answer is 42.',
      0,
      ['The answer is 42.'],
    ],
    [
      'repairs text whose start was lost',
      [' is 42.'],
      'The answer is 42.',
      0,
      ['The answer is 42.'],
    ],
    ['repairs a gap in the middle', ['The is 42.'], 'The answer is 42.', 0, ['The answer is 42.']],
    ['completes the last piece only', ['One. ', 'Tw'], 'One. Two.', 0, ['One. ', 'Two.']],
    [
      'moves the text to the piece with the gap',
      ['On ', 'Two.'],
      'One. Two.',
      0,
      ['One. Two.', null],
    ],
    ['leaves text recorded before a message', ['One. ', 'Two.'], 'Two.', 1, ['One. ', 'Two.']],
    ['repairs only the text after a message', ['One. ', 'Tw'], 'Two.', 1, ['One. ', 'Two.']],
    ['adds the text after a message when it was lost', ['One. '], 'Two.', 1, null],
  ])('%s', (_, pieces, recorded, from, settled) => {
    expect(settlePieces(pieces, recorded, from)).toEqual(settled);
  });
});
