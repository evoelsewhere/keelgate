'use client';

/**
 * @tier 3 — chat-scoped. The chat page's heading, played once on load: the words rise in one after
 * another with the viewer's name last. Under reduced motion they show in place. The picked agent's
 * avatar stands above it, so the heading carries no mark of its own.
 */

import { Heading, Reveal, Stack } from '@keelgate/hades';

/** Milliseconds for one word, and for all of them from the first starting to the last landing. */
const WORD = 280;
const WORDS = 600;

/** "What should we work on next, <name>?", one item per word for the reveal. */
function wordsOf(name?: string): string[] {
  const words = ['What', 'should', 'we', 'work', 'on', name ? 'next,' : 'next?'];
  if (name) words.push(`${name}?`);
  return words.flatMap((w, i) => (i ? [' ', w] : [w]));
}

export function HeadingReveal({ name }: { name?: string }) {
  const words = wordsOf(name);
  const count = (words.length + 1) / 2;
  return (
    <Stack align="center" textAlign="center">
      <Heading variant="section">
        <Reveal duration={WORD} stagger={(WORDS - WORD) / (count - 1)}>
          {words}
        </Reveal>
      </Heading>
    </Stack>
  );
}
