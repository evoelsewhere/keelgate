'use client';

/**
 * @tier 3 — run-page-scoped. One call of the run on one line: when, what kind, the command or file, what
 * is wrong with it or the lines it changed, and how long it took. It opens to the whole call.
 */

import { memo, useState } from 'react';
import { Button, Icon, Stack, Text, type IconName } from '@keelgate/hades';
import { plural } from '@keelgate/utils';
import { clockOf, commandParts, formatSpan, type Step, type StepKind } from '../_lib/run-view';
import { factsOf, isSameLine, problemOf, splitPath, type Line } from '../_lib/run-activity';
import { NOWRAP, RING } from '../_lib/run-styles';
import { useRunLayout } from '../_lib/run-layout';
import { DiffLines, LineCounts } from './diff-lines';
import { Elapsed } from './elapsed';
import { Thought } from './thinking-row';

const KIND_ICON: Record<StepKind, IconName> = {
  read: 'file-text',
  edit: 'edit',
  execute: 'square-terminal',
  search: 'search',
  fetch: 'globe',
  think: 'sparkles',
  mcp: 'network',
  subagent: 'bot',
  sandbox: 'box',
  other: 'wrench',
};

/** The kinds whose line shows a file or a command, and leaves the verb to the icon. */
const NAMED: ReadonlySet<StepKind> = new Set(['read', 'edit', 'execute']);

const kb = (bytes: number) => `${Math.round(bytes / 1024)} KB`;

/** How many of the words after a program name what it does: "go test", "gh pr create". */
const SUBCOMMANDS: Record<string, number> = {
  cargo: 1,
  docker: 1,
  gh: 2,
  git: 1,
  go: 1,
  kubectl: 1,
  make: 1,
  npm: 1,
  pnpm: 1,
  uv: 1,
  yarn: 1,
};

/** A command as what runs and what it runs with. */
export function splitCommand(command: string): { head: string; rest: string } {
  const words = command.split(' ');
  const most = 1 + (SUBCOMMANDS[words[0] ?? ''] ?? 0);
  let n = 1;
  while (n < most && /^[a-z][a-z-]*$/.test(words[n] ?? '')) n++;
  return { head: words.slice(0, n).join(' '), rest: words.slice(n).join(' ') };
}

/** Everything a call recorded: the whole command, its full output and each file's diff lines. */
function CallDetail({ step, nested }: { step: Step; nested: Step[] }) {
  return (
    <Stack
      gap="snug"
      overflowY="auto"
      // It scrolls on its own, so the keyboard has to reach it.
      tabIndex={0}
      role="group"
      aria-label="The whole call"
      style={{
        boxShadow: RING,
        background: 'color-mix(in oklch, var(--color-foreground) 2.5%, transparent)',
        borderRadius: 8,
        padding: '10px 14px',
        maxHeight: 480,
        overflowWrap: 'anywhere',
      }}
    >
      {step.command && (
        <Text size="caption" mono preserveWhitespace style={{ lineHeight: 1.6 }}>
          {step.command}
        </Text>
      )}
      {step.diffs?.map((d, i) => (
        <Stack key={`${d.path}-${i}`} gap="tight">
          <Text size="caption" weight="strong">
            {d.path}
          </Text>
          {d.lines && <DiffLines lines={d.lines} />}
        </Stack>
      ))}
      {step.kind === 'think' ? (
        <Thought text={step.output ?? ''} />
      ) : (
        step.output && (
          <Text size="caption" mono preserveWhitespace color="muted" style={{ lineHeight: 1.6 }}>
            {step.output}
          </Text>
        )
      )}
      {step.truncated && (
        <Text size="caption" color="subtle">
          Recorded result cut at 64 KB
          {step.truncated.originalBytes ? ` of ${kb(step.truncated.originalBytes)}` : ''}.
        </Text>
      )}
      {nested.length > 0 && (
        <Stack
          gap="none"
          role="group"
          aria-label={step.kind === 'subagent' ? 'Calls of the subagent' : 'Calls of the program'}
        >
          {nested.map((s) => (
            <CallLine key={s.id} step={s} />
          ))}
        </Stack>
      )}
    </Stack>
  );
}

const thoughtWords = (step: Step) =>
  (step.durationMs ?? 0) >= 1000 ? `${step.verb} for ${formatSpan(step.durationMs!)}` : step.verb;

/** What a call was about, as what stands out and what follows it. */
function wordsOf(step: Step): { head: string; rest: string } {
  if (step.kind === 'read' || step.kind === 'edit') {
    const { name, dir } = splitPath(step.target);
    return { head: name, rest: dir };
  }
  if (step.kind === 'execute') return splitCommand(commandParts(step)[0] ?? '');
  if (step.kind === 'think') return { head: '', rest: thoughtWords(step) };
  return step.verb ? { head: step.verb, rest: step.target } : { head: step.target, rest: '' };
}

function Target({ step }: { step: Step }) {
  const { head, rest } = wordsOf(step);
  return (
    <Text
      as="span"
      size="supporting"
      mono={step.kind !== 'think'}
      align="start"
      truncate
      style={{ flex: '1 1 0', minWidth: 0 }}
    >
      {head && (
        <Text as="span" size="supporting" weight="strong" mono={NAMED.has(step.kind)}>
          {head}
        </Text>
      )}
      {head && rest && ' '}
      {rest && (
        <Text
          as="span"
          size="supporting"
          mono={step.kind !== 'think'}
          color={step.kind === 'execute' ? 'muted' : 'subtle'}
        >
          {rest}
        </Text>
      )}
    </Text>
  );
}

/** "12 calls, 2 problems", of the calls a subagent or a program made. */
function nestedWords(nested: Step[]): string {
  const { calls, problems } = factsOf(nested.map((step) => ({ type: 'call', step, nested: [] })));
  return [plural(calls, 'call', 'calls'), problems > 0 && plural(problems, 'problem', 'problems')]
    .filter(Boolean)
    .join(', ');
}

/** A short fact at the end of a line. */
function Aside({ children }: { children: string }) {
  return (
    <Text as="span" size="caption" color="subtle" tabular style={NOWRAP}>
      {children}
    </Text>
  );
}

export function CallLine({ step, nested = [] }: { step: Step; nested?: Step[] }) {
  const [open, setOpen] = useState(false);
  const phone = useRunLayout() === 'phone';
  const running = step.status === 'running';
  const problem = problemOf(step);
  const time = step.call.startedAt ? clockOf(new Date(step.call.startedAt).toISOString()) : '';
  const diffs = step.diffs?.filter((d) => d.lines !== null) ?? [];
  const parts = commandParts(step).length;
  const opens = nested.length > 0 || (!running && (parts > 1 || !!step.output || diffs.length > 0));

  const line = (
    <Stack
      direction="horizontal"
      align="center"
      gap="snug"
      grow
      minWidth="none"
      style={{
        minHeight: 32,
        paddingInline: 8,
        borderRadius: 6,
        ...(problem && {
          background: 'color-mix(in oklch, var(--color-status-error) 9%, transparent)',
        }),
      }}
    >
      <Text as="span" size="caption" color="subtle" tabular style={{ ...NOWRAP, width: 38 }}>
        {time}
      </Text>
      {/* The spaces take no room in the row. They keep the parts of its name apart. */}{' '}
      <Icon
        name={running ? 'loader' : KIND_ICON[step.kind]}
        spin={running}
        size="2xs"
        color={problem ? 'status-error' : running ? 'accent' : 'subtle'}
        label={NAMED.has(step.kind) ? step.verb : ''}
      />
      <Target step={step} /> {parts > 1 && <Aside>{`+${parts - 1} more`}</Aside>}{' '}
      {nested.length > 0 && <Aside>{nestedWords(nested)}</Aside>}{' '}
      {problem ? (
        <Text
          as="span"
          size="caption"
          color="status-error"
          truncate
          style={{ flexShrink: 0, maxWidth: phone ? '9rem' : '18rem' }}
        >
          {problem.words}
        </Text>
      ) : (
        <LineCounts
          added={diffs.reduce((n, d) => n + d.added, 0)}
          removed={diffs.reduce((n, d) => n + d.removed, 0)}
        />
      )}{' '}
      <Stack align="end" shrink style={{ minWidth: phone ? 0 : 52 }}>
        {running ? (
          <Elapsed since={step.since} />
        ) : (
          // Under a second says no more than that it was quick.
          (step.durationMs ?? 0) >= 1000 &&
          step.kind !== 'think' && <Aside>{formatSpan(step.durationMs!)}</Aside>
        )}
      </Stack>
    </Stack>
  );
  if (!opens) return line;
  return (
    <Stack gap="tight" minWidth="none">
      <Button
        variant="ghost"
        size="tile"
        fullWidth
        aria-expanded={open}
        onClick={() => setOpen(!open)}
      >
        {line}
      </Button>
      {open && (
        <Stack minWidth="none" style={{ padding: phone ? '0 0 8px' : '0 8px 8px 74px' }}>
          <CallDetail step={step} nested={nested} />
        </Stack>
      )}
    </Stack>
  );
}

/** Drawn again only when its call or one inside it changed: the lines are made anew each time. */
export const CallRow = memo(
  function CallRow({ line }: { line: Extract<Line, { type: 'call' }> }) {
    return <CallLine step={line.step} nested={line.nested} />;
  },
  (a, b) => isSameLine(a.line, b.line),
);
