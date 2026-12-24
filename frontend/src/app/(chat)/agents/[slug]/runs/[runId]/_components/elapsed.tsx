'use client';

/** @tier 3 — run-page-scoped. How long something has been going on, counted here so that a second that passes draws nothing else. */

import { Text } from '@keelgate/hades';
import { useNow } from '../_hooks/use-now';
import { formatSpan } from '../_lib/run-view';
import { NOWRAP } from '../_lib/run-styles';

/** `since` is a browser time in ms. Nothing shows in the first second, so a quick step stays quiet. */
export function Elapsed({ since }: { since: number | undefined }) {
  const now = useNow(since !== undefined);
  const ms = since === undefined ? 0 : now - since;
  if (ms < 1000) return null;
  return (
    <Text as="span" size="caption" color="subtle" tabular style={NOWRAP}>
      {formatSpan(ms)}
    </Text>
  );
}
