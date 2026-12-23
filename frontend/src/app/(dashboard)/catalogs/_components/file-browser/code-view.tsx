'use client';

/**
 * @tier 3 — catalogs-scoped. Source text with line numbers. A long file is drawn in steps, so that
 * a file of a megabyte costs no more on screen than a short one until someone asks for the rest.
 */

import { Fragment, memo, useEffect, useMemo, useRef, useState } from 'react';
import { Button, Stack, Text } from '@keelgate/hades';
import { CODE_LINE_HEIGHT } from '@keelgate/components';
import { visible } from '../../_utils/visible';
import { highlight, type Token, type TokenKind } from './highlight';

export const LINE_STEP = 1000;
/** A minified file is one very long line, so a step is bounded in characters too. */
const CHAR_STEP = 100_000;

const COLOR: Record<TokenKind, 'subtle' | 'muted' | 'accent' | 'foreground'> = {
  comment: 'subtle',
  string: 'muted',
  keyword: 'accent',
  number: 'foreground',
};

const ITALIC = { fontStyle: 'italic' } as const;
const LINE = { lineHeight: CODE_LINE_HEIGHT, whiteSpace: 'pre' } as const;
const UNSELECTABLE = { ...LINE, userSelect: 'none', minWidth: '5ch' } as const;

interface Step {
  start: number;
  lines: Token[][];
}

/** Steps of at most LINE_STEP lines and about CHAR_STEP characters; a longer line is cut. */
export function toSteps(lines: Token[][]): Step[] {
  const steps: Step[] = [];
  let step: Step = { start: 1, lines: [] };
  let chars = 0;
  lines.forEach((line, i) => {
    const length = line.reduce((sum, token) => sum + token.text.length, 0);
    if (step.lines.length >= LINE_STEP || (step.lines.length > 0 && chars + length > CHAR_STEP)) {
      steps.push(step);
      step = { start: i + 1, lines: [] };
      chars = 0;
    }
    step.lines.push(
      length > CHAR_STEP
        ? [
            {
              text: line
                .map((t) => t.text)
                .join('')
                .slice(0, CHAR_STEP),
            },
            { text: ` … line cut, ${length.toLocaleString('en-US')} characters`, kind: 'comment' },
          ]
        : line,
    );
    chars += Math.min(length, CHAR_STEP);
  });
  steps.push(step);
  return steps;
}

const Block = memo(function Block({ start, lines, mark }: Step & { mark?: boolean }) {
  const ref = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (mark) ref.current?.scrollIntoView?.({ block: 'center' });
  }, [mark]);
  return (
    <Stack
      ref={ref}
      direction="horizontal"
      gap="comfortable"
      paddingInline="cozy"
      {...(mark && {
        'data-slot': 'marked-line',
        style: {
          background: 'var(--color-accent-subtle)',
          boxShadow: 'inset 2px 0 0 var(--color-accent)',
          width: 'max-content',
          minWidth: '100%',
        },
      })}
    >
      <Text
        as="span"
        size="caption"
        mono
        tabular
        color="subtle"
        align="end"
        aria-hidden="true"
        style={UNSELECTABLE}
      >
        {lines.map((_, i) => start + i).join('\n')}
      </Text>
      <Text as="span" size="caption" mono style={LINE}>
        {lines.map((line, i) => (
          <Fragment key={start + i}>
            {i > 0 && '\n'}
            {line.map((token, j) =>
              token.kind ? (
                <Text
                  key={j}
                  as="span"
                  size="caption"
                  mono
                  color={COLOR[token.kind]}
                  {...(token.kind === 'comment' && { style: ITALIC })}
                >
                  {token.text}
                </Text>
              ) : (
                token.text
              ),
            )}
          </Fragment>
        ))}
      </Text>
    </Stack>
  );
});

/** The step's lines, with the marked line in a block of its own. */
function split(step: Step, line: number | undefined): (Step & { mark?: boolean })[] {
  const at = line === undefined ? -1 : line - step.start;
  if (at < 0 || at >= step.lines.length) return [step];
  return [
    { start: step.start, lines: step.lines.slice(0, at) },
    { start: step.start + at, lines: [step.lines[at]!], mark: true },
    { start: step.start + at + 1, lines: step.lines.slice(at + 1) },
  ].filter((part) => part.lines.length > 0);
}

interface CodeViewProps {
  content: string;
  language?: string | undefined;
  /** A line to mark and bring into view. */
  line?: number | undefined;
}

export function CodeView({ content, language, line }: CodeViewProps) {
  const steps = useMemo(
    () => toSteps(highlight(visible(content.replace(/\r\n/g, '\n').replace(/\n$/, '')), language)),
    [content, language],
  );
  const needed = line ? steps.filter((s) => s.start <= line).length : 1;
  const [asked, setShown] = useState(1);
  const shown = Math.min(steps.length, Math.max(asked, needed));
  const total = steps.at(-1)!.start + steps.at(-1)!.lines.length - 1;
  const rest = steps[shown];

  return (
    <Stack gap="snug" paddingBlock="snug">
      <Stack
        gap="none"
        overflow="auto"
        tabIndex={0}
        role="region"
        aria-label="File source"
        align="start"
      >
        {steps
          .slice(0, shown)
          .flatMap((step) => split(step, line).map((part) => <Block key={part.start} {...part} />))}
      </Stack>
      {rest && (
        <Stack direction="horizontal" align="center" gap="snug" paddingInline="cozy" wrap>
          <Button variant="outline" size="sm" onClick={() => setShown(shown + 1)}>
            Show {rest.lines.length.toLocaleString('en-US')} more lines
          </Button>
          <Text size="caption" color="subtle">
            {(rest.start - 1).toLocaleString('en-US')} of {total.toLocaleString('en-US')} lines
            shown
          </Text>
        </Stack>
      )}
    </Stack>
  );
}
