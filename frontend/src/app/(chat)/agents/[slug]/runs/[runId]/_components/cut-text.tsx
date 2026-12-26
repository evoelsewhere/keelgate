'use client';

/** @tier 3 — run-page-scoped. A name or an id that may be cut for its place, whole on hover and on focus. */

import { Text, Tooltip, TooltipContent, TooltipTrigger } from '@keelgate/hades';

export function CutText({ text, full = text }: { text: string; full?: string }) {
  return (
    <Tooltip>
      <TooltipTrigger asChild>
        <Text as="span" size="caption" mono truncate tabIndex={0} style={{ lineHeight: 1.5 }}>
          {text}
        </Text>
      </TooltipTrigger>
      <TooltipContent style={{ maxWidth: 420, overflowWrap: 'anywhere' }}>{full}</TooltipContent>
    </Tooltip>
  );
}
