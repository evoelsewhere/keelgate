'use client';

/**
 * @tier 3 — run-page-scoped. What the agent is thinking now: the last lines of it, quieter than its
 * words. Once it is done, `QuietLine` holds it as one line.
 */

import { Icon, Stack, Text } from '@keelgate/hades';
import type { Step } from '../_lib/run-view';
import { Elapsed } from './elapsed';

const LINE = 1.6;
/** Four lines of 14 px: enough to follow a thought, and the page does not run away with it. */
const HEIGHT = 4 * 14 * LINE;

/** Reasoning, as plain prose: it is not written to be read as a document. */
export function Thought({ text }: { text: string }) {
  return (
    <Text size="supporting" color="muted" preserveWhitespace style={{ lineHeight: LINE }}>
      {text}
    </Text>
  );
}

export function ThinkingRow({ step }: { step: Step }) {
  return (
    <Stack gap="tight">
      <Stack direction="horizontal" align="center" gap="snug" style={{ paddingInline: 2 }}>
        <Icon name="sparkles" size="2xs" color="accent" label="" />
        <Text as="span" size="supporting" color="muted">
          {step.verb}
        </Text>
        <Elapsed since={step.since} />
      </Stack>
      {step.output && (
        // The text stands on the foot of the box, so its last lines show and the first fade out.
        <Stack
          justify="end"
          overflow="hidden"
          aria-hidden
          style={{
            maxHeight: HEIGHT,
            paddingInlineStart: 24,
            maskImage: 'linear-gradient(to bottom, transparent, black 2.5em)',
          }}
        >
          <Stack shrink>
            <Thought text={step.output.trimEnd()} />
          </Stack>
        </Stack>
      )}
    </Stack>
  );
}
