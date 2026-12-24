/**
 * Splits markdown that is still being written into blocks, so that only the last one is read again
 * with each new word. It cuts before a line that surely starts a block of its own: after an empty
 * line, outside a code fence, and not indented, a list item, a quote or a table row, which can belong
 * to what stands above it. The blocks joined are the text.
 */
export function splitMarkdown(text: string): string[] {
  const blocks: string[] = [];
  let start = 0;
  let at = 0;
  let fence = '';
  let afterEmpty = false;
  while (at < text.length) {
    const end = text.indexOf('\n', at);
    const next = end < 0 ? text.length : end + 1;
    const line = text.slice(at, end < 0 ? undefined : end);
    const mark = /^ {0,3}(`{3,}|~{3,})/.exec(line)?.[1];
    if (fence) {
      if (mark?.startsWith(fence)) fence = '';
    } else {
      if (afterEmpty && at > start && STARTS_BLOCK.test(line)) {
        blocks.push(text.slice(start, at));
        start = at;
      }
      if (mark) fence = mark;
    }
    afterEmpty = line.trim() === '';
    at = next;
  }
  if (start < text.length) blocks.push(text.slice(start));
  return blocks;
}

/** A line that continues nothing. One that is a lone digit or dash may still become a list item. */
const STARTS_BLOCK = /^(?!\s|[-*+](?:\s|$)|\d{1,9}(?:[.)]?\s|[.)]?$)|>|\||\[)/;
