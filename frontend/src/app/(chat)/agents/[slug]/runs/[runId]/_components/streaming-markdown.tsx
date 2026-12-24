'use client';

/**
 * @tier 3 — run-page-scoped. The agent's words while it writes them, with the cursor after the last
 * one. A block that is finished is not drawn again.
 */

import { memo } from 'react';
import { Stack, StreamingCursor } from '@keelgate/hades';
import { InstructionsMarkdown } from '@keelgate/components';
import { splitMarkdown } from '../_lib/split-markdown';

const Block = memo(InstructionsMarkdown);
const CURSOR = <StreamingCursor />;

export function StreamingMarkdown({ text }: { text: string }) {
  const blocks = splitMarkdown(text);
  return (
    // The gap is the one between two blocks of one text.
    <Stack gap="snug" align="stretch">
      {blocks.map((block, i) => (
        <Block key={i} content={block} {...(i === blocks.length - 1 && { tail: CURSOR })} />
      ))}
    </Stack>
  );
}
