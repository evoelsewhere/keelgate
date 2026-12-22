/**
 * Fits the recorded text of a paragraph to the pieces the page streamed for it. A paragraph has
 * several pieces when something, such as a message sent meanwhile, was placed in the middle of it.
 *
 * Returns the new text of each piece, null for a piece to remove, or null when nothing was streamed
 * and the recorded text is to be added. `from` is the first piece the recorded text can cover: the
 * platform records the text before a message on its own, so the text after it starts there.
 */
export function settlePieces(
  pieces: string[],
  recorded: string,
  from = 0,
): (string | null)[] | null {
  const streamed = pieces.join('');
  // Nothing was lost. An earlier part may have been recorded without this page being told.
  if (pieces.length > 0 && streamed.endsWith(recorded)) return pieces;
  const start = recorded.startsWith(streamed) ? 0 : from;
  if (start >= pieces.length) return null;
  const settled: (string | null)[] = pieces.slice(0, start);
  let rest = recorded;
  for (let i = start; i < pieces.length; i++) {
    // A piece that is right stays where it is, so what was placed after it does not move.
    const keep = i < pieces.length - 1 && rest.startsWith(pieces[i]);
    settled.push(keep ? pieces[i] : rest || null);
    rest = keep ? rest.slice(pieces[i].length) : '';
  }
  return settled;
}
