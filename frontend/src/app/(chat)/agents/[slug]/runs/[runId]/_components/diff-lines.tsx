/** @tier 3 — run-page-scoped. The lines of a diff, each with its sign, so that its colour is not all that tells. */

import { memo } from 'react';
import { Stack, Text } from '@keelgate/hades';
import type { DiffLine } from '../_lib/run-view';
import { NOWRAP } from '../_lib/run-styles';

const TINT = {
  add: 'color-mix(in oklch, var(--color-status-healthy) 9%, transparent)',
  del: 'color-mix(in oklch, var(--color-status-error) 9%, transparent)',
  ctx: undefined,
};

export const DiffLines = memo(function DiffLines({ lines }: { lines: DiffLine[] }) {
  return (
    <Stack gap="none">
      {lines.map((l, i) => (
        <Text
          key={i}
          size="caption"
          mono
          preserveWhitespace
          color={l.kind === 'ctx' ? 'subtle' : 'foreground'}
          style={{
            background: TINT[l.kind],
            // The usual paragraph overlaps its neighbours, which would show in the shades.
            lineHeight: 1.6,
            marginBlock: 0,
            overflowWrap: 'anywhere',
            // The lines of a long one stand under its text, not under its sign.
            paddingInline: '3ch 6px',
            textIndent: '-2ch',
          }}
        >
          {l.kind === 'add' ? '+ ' : l.kind === 'del' ? '− ' : '  '}
          {l.text}
        </Text>
      ))}
    </Stack>
  );
});

/** "+21 −4": what an edit added and took out. */
export function LineCounts({ added, removed }: { added: number; removed: number }) {
  if (!added && !removed) return null;
  return (
    <Text as="span" size="caption" mono style={NOWRAP}>
      {added > 0 && (
        <Text as="span" size="caption" mono color="status-healthy">
          +{added}
        </Text>
      )}
      {added > 0 && removed > 0 && ' '}
      {removed > 0 && (
        <Text as="span" size="caption" mono color="status-error">
          −{removed}
        </Text>
      )}
    </Text>
  );
}
