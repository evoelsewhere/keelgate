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
/** Fixed for seven words: a name that arrives late must not start the reveal again. */
const STAGGER = (WORDS - WORD) / 6;

/** "What should we work on next, <name>?", one item per word for the reveal. */
function wordsOf(name?: string): string[] {
  const words = ['What', 'should', 'we', 'work', 'on', name ? 'next,' : 'next?'];
  if (name) words.push(`${name}?`);
  return words.flatMap((w, i) => (i ? [' ', w] : [w]));
}

export function HeadingReveal({ name }: { name?: string }) {
  const words = wordsOf(name);
  return (
    <Stack align="center" textAlign="center">
      <Heading variant="section" level={1}>
        <Reveal duration={WORD} stagger={STAGGER}>
          {words}
        </Reveal>
      </Heading>
    </Stack>
  );
}
