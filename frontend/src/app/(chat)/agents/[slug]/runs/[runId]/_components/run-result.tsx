'use client';

/**
 * @tier 3 — run-page-scoped. The Result tab: what became of the run and the agent's answer, set for
 * reading, then what it changed, whom it handed the work to and what went wrong on the way.
 */

import { useMemo, type ReactNode } from 'react';
import Link from 'next/link';
import { Anchor, Button, Grid, Icon, Stack, Text } from '@keelgate/hades';
import { InstructionsMarkdown } from '@keelgate/components';
import { APP_ROUTES } from '@keelgate/lib/routing';
import { plural } from '@keelgate/utils';
import { useRunsQuery } from '../_hooks/use-runs-query';
import type { ChainRun } from '../_lib/chain-runs';
import {
  answerOf,
  problemOf,
  splitPath,
  type ChangedFile,
  type Filter,
} from '../_lib/run-activity';
import { NOWRAP, READING_WIDTH } from '../_lib/run-styles';
import { knownStepOf, type RunView } from '../_lib/run-view';
import { LineCounts } from './diff-lines';
import type { MayStart } from './run-actions';
import { RecordDeleted, RunOutcome } from './run-outcome';

function Box({ title, children }: { title: string; children: ReactNode }) {
  return (
    <Stack
      gap="snug"
      minWidth="none"
      role="region"
      aria-label={title}
      style={{ borderTop: '1px solid var(--color-border-subtle)', paddingTop: 12 }}
    >
      <Text size="caption" color="subtle">
        {title}
      </Text>
      {children}
    </Stack>
  );
}

function Row({ children, end }: { children: ReactNode; end: ReactNode }) {
  return (
    <Stack direction="horizontal" align="center" justify="between" gap="cozy" minWidth="none">
      {children}
      {end}
    </Stack>
  );
}

/** A link of a column into another tab. */
function More({ onClick, children }: { onClick: () => void; children: ReactNode }) {
  return (
    <Stack direction="horizontal" style={{ marginInlineStart: -6 }}>
      <Button variant="muted" size="xs" onClick={onClick} style={{ paddingInline: 6 }}>
        {children}
        <Icon name="chevron-right" size="2xs" label="" />
      </Button>
    </Stack>
  );
}

/** How many files a box names before "4 more files". */
const FILES = 3;

function Changed({ files, onFile }: { files: ChangedFile[]; onFile: (path?: string) => void }) {
  const rest = files.length - FILES;
  return (
    <Box title="Changed">
      {files.slice(0, FILES).map((file) => (
        <Row key={file.path} end={<LineCounts added={file.added} removed={file.removed} />}>
          <Button
            variant="ghost"
            size="tile"
            title={file.path}
            onClick={() => onFile(file.path)}
            style={{ minWidth: 0 }}
          >
            <Text as="span" size="supporting" mono truncate>
              {splitPath(file.path).name}
            </Text>
          </Button>
        </Row>
      ))}
      <More onClick={() => onFile()}>
        {rest > 0 ? `${plural(rest, 'more file', 'more files')}` : 'See the changes'}
      </More>
    </Box>
  );
}

const OUTCOME_COLOR = {
  good: 'status-healthy',
  bad: 'status-error',
  open: 'accent',
  quiet: 'subtle',
} as const;

function HandedOn({ runs }: { runs: ChainRun[] }) {
  const runsQuery = useRunsQuery();
  return (
    <Box title="Handed on to">
      {runs.map((r) => (
        <Row
          key={r.id}
          end={
            <Text size="caption" color={OUTCOME_COLOR[r.outcome.tone]} style={NOWRAP}>
              {r.outcome.words}
            </Text>
          }
        >
          <Text size="supporting" title={r.label} truncate>
            <Anchor asChild size="inherit">
              <Link
                href={APP_ROUTES.agents.run(r.slug, r.id, runsQuery)}
                aria-label={`${r.label}, started ${r.meta}`}
              >
                {r.label}
              </Link>
            </Anchor>
          </Text>
        </Row>
      ))}
    </Box>
  );
}

const PROBLEM_ROWS = [
  ['command', 'Commands that failed'],
  ['time', 'Out of time'],
  ['call', 'Other calls that failed'],
  ['denied', 'Blocked by policy'],
] as const;

function Problems({ run, onShow }: { run: RunView; onShow: () => void }) {
  const counts = useMemo(() => {
    const n = { command: 0, time: 0, call: 0, denied: 0 };
    for (const e of run.entries) {
      if (e.type !== 'call') continue;
      const step = knownStepOf(e.call);
      const problem = problemOf(step);
      if (!problem) continue;
      n[problem.kind !== 'failed' ? problem.kind : step.kind === 'execute' ? 'command' : 'call']++;
    }
    return n;
  }, [run.entries]);
  const rows = PROBLEM_ROWS.filter(([key]) => counts[key] > 0);
  if (!rows.length) return null;
  return (
    <Box title="Problems on the way">
      {rows.map(([key, label]) => (
        <Row
          key={key}
          end={
            <Text size="supporting" tabular>
              {counts[key]}
            </Text>
          }
        >
          <Text size="supporting" color="muted">
            {label}
          </Text>
        </Row>
      ))}
      <More onClick={onShow}>See them in Activity</More>
    </Box>
  );
}

export function RunResult({
  run,
  files,
  handedTo,
  canRaiseBudget,
  may,
  onActivity,
  onFile,
  grades,
  actions,
}: {
  run: RunView;
  files: ChangedFile[];
  /** The runs that went on with this one's work. */
  handedTo: ChainRun[];
  canRaiseBudget: boolean;
  may: MayStart;
  onActivity: (show: Filter) => void;
  /** Opens Changes, at one file or at the first. */
  onFile: (path?: string) => void;
  /** The run's grades, where the page has no room for them beside it. */
  grades?: ReactNode;
  /** What a person can do with a run that is over. */
  actions?: ReactNode;
}) {
  const answer = useMemo(() => answerOf(run.entries), [run.entries]);
  // A run cut short left words, not an answer to its task.
  const done = run.state === 'completed' || run.state === 'idle';
  const answered = done && !!answer?.final;
  const atWork = run.state === 'active' || run.state === 'completing';
  return (
    <Stack gap="relaxed" minWidth="none">
      {run.recordDeleted && <RecordDeleted record={run.recordDeleted} />}
      <RunOutcome run={run} answered={answered} canRaiseBudget={canRaiseBudget} may={may} />
      {answer && !atWork && (
        <Stack gap="snug" minWidth="none" style={{ maxWidth: READING_WIDTH }}>
          {!answered && (
            <Text size="caption" color="subtle">
              The last thing {run.agent.name} said
            </Text>
          )}
          <InstructionsMarkdown content={answer.text} reading />
        </Stack>
      )}
      <Grid
        gap="comfortable"
        style={{ gridTemplateColumns: 'repeat(auto-fill, minmax(min(100%, 210px), 1fr))' }}
      >
        {files.length > 0 && <Changed files={files} onFile={onFile} />}
        {handedTo.length > 0 && <HandedOn runs={handedTo} />}
        <Problems run={run} onShow={() => onActivity('problems')} />
      </Grid>
      {grades}
      {actions}
    </Stack>
  );
}
