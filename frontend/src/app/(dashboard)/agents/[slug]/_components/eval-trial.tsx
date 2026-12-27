'use client';

/**
 * @tier 3 · agents/[slug]-scoped. One comparison: its verdict in words, what differs, each case with
 * the runs of both versions, and what it cost. It is read again until it ends.
 */

import { useState } from 'react';
import Link from 'next/link';
import {
  Alert,
  Anchor,
  Badge,
  Button,
  Callout,
  Card,
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
  ConfirmDialog,
  EmptyState,
  FactList,
  Heading,
  Icon,
  List,
  ListItem,
  Skeleton,
  Stack,
  Text,
} from '@keelgate/hades';
import { LocalTime } from '@keelgate/components';
import { ApiRoute } from '@keelgate/lib/routing/api-routes';
import { APP_ROUTES } from '@keelgate/lib/routing/routes';
import type { CaseAnswer, EvalResult, EvalsResponse, EvalTrial } from '@keelgate/shared/api';
import { fmtDateTime, fmtUsd, plural } from '@keelgate/utils';
import { ConfigChangeDetails } from '../../_components/config-change-details';
import { TabSection } from '../../_components/tab-section';
import { useReadWhile } from '../../_hooks/use-read-while';
import { changeWords, hasDetails } from '../../_lib/config-changes';
import {
  CASE_VERDICT,
  caseRuns,
  countWords,
  isOpen,
  sameVersion,
  trialWords,
  type SideCount,
} from '../../_lib/eval-words';
import { evalFailure, stopTrial } from '../_services/evals-api';
import { EvalApplyDialog } from './eval-apply-dialog';

const WRAP = { overflowWrap: 'anywhere' } as const;

const ANSWER: Record<CaseAnswer['verdict'], string> = {
  pass: 'Right',
  fail: 'Wrong',
  uncertain: 'Uncertain',
  error: 'No answer',
};

/** How one run went, as a word and the colour of its dot. */
function runWords(r: EvalResult): {
  label: string;
  tone: 'healthy' | 'error' | 'pending' | 'muted';
} {
  switch (r.state) {
    case 'running':
      return { label: 'Running', tone: 'pending' };
    case 'checking':
      return { label: 'Being checked', tone: 'pending' };
    case 'error':
      return { label: 'No result', tone: 'muted' };
    case 'done':
      return r.passed ? { label: 'Passed', tone: 'healthy' } : { label: 'Failed', tone: 'error' };
  }
}

function RunRow({ r, number, slug }: { r: EvalResult; number: number; slug: string }) {
  const words = runWords(r);
  return (
    <Stack gap="snug" minWidth="none">
      <Stack direction="horizontal" align="center" gap="snug" wrap>
        <Badge variant={words.tone} size="sm">
          {words.label}
        </Badge>
        <Text size="supporting">
          {r.side === 'before' ? 'Present version' : 'New version'}, run {number}
        </Text>
        {r.cost_usd > 0 && (
          <Text size="caption" color="muted" tabular>
            {fmtUsd(r.cost_usd)}
          </Text>
        )}
        <Anchor asChild size="sm">
          <Link href={APP_ROUTES.agents.run(slug, r.run_id)} prefetch={false}>
            Open run
          </Link>
        </Anchor>
      </Stack>
      {r.output && (
        <Card inset>
          <Stack padding="cozy" maxHeight="scroll-md" overflowY="auto" minWidth="none">
            <Text
              size="caption"
              mono
              preserveWhitespace
              tabIndex={0}
              aria-label={`Output of run ${number}`}
              style={{ ...WRAP, lineHeight: 1.6 }}
            >
              {r.output}
            </Text>
          </Stack>
        </Card>
      )}
      {(r.answers ?? []).map((a) => (
        <Text key={a.question} size="caption" color="muted" style={{ ...WRAP, lineHeight: 1.5 }}>
          {a.question}{' '}
          <Text as="span" size="caption">
            {ANSWER[a.verdict]}
            {a.reason && `: ${a.reason}`}
          </Text>
        </Text>
      ))}
    </Stack>
  );
}

function Side({ label, count, open }: { label: string; count: SideCount; open: boolean }) {
  return (
    <Stack gap="tight" minWidth="none" style={{ flex: '1 1 9rem' }}>
      <Text size="caption" color="muted">
        {label}
      </Text>
      <Text size="supporting" tabular>
        {countWords(count, open)}
      </Text>
    </Stack>
  );
}

function CaseRow({
  trial,
  id,
  name,
  slug,
}: {
  trial: EvalTrial;
  id: string;
  name: string;
  slug: string;
}) {
  const [open, setOpen] = useState(false);
  const { runs, before, after } = caseRuns(trial, id);
  const verdict = trial.case_verdicts?.[id];
  const words = verdict && CASE_VERDICT[verdict];
  return (
    <Collapsible open={open} onOpenChange={setOpen}>
      <Stack gap="cozy" padding="comfortable" minWidth="none">
        <Stack
          direction={{ base: 'vertical', lg: 'horizontal' }}
          gap={{ base: 'cozy', lg: 'comfortable' }}
          minWidth="none"
        >
          <Stack gap="tight" minWidth="none" style={{ flex: '2 1 0' }}>
            <Text size="supporting" weight="emphasis" style={WRAP}>
              {name}
            </Text>
            <Stack direction="horizontal" align="center" gap="snug" wrap>
              <Badge variant={words?.tone ?? 'muted'} size="sm">
                {words?.label ?? (isOpen(trial) ? 'Not done yet' : 'Not finished')}
              </Badge>
              {words?.why && (
                <Text size="caption" color="muted">
                  {words.why}
                </Text>
              )}
            </Stack>
          </Stack>
          <Stack direction="horizontal" gap="comfortable" wrap style={{ flex: '2 1 0' }}>
            <Side label="Present version" count={before} open={isOpen(trial)} />
            <Side label="New version" count={after} open={isOpen(trial)} />
          </Stack>
        </Stack>
        {runs.length > 0 && (
          <>
            <Stack direction="horizontal">
              <CollapsibleTrigger asChild>
                <Button
                  variant="ghost"
                  size="sm"
                  aria-label={`${open ? 'Hide' : 'Show'} the runs of ${name}`}
                >
                  {open ? 'Hide runs' : `Show ${plural(runs.length, 'run', 'runs')}`}
                  <Icon name={open ? 'chevron-up' : 'chevron-down'} size="2xs" />
                </Button>
              </CollapsibleTrigger>
            </Stack>
            <CollapsibleContent>
              <Stack gap="comfortable">
                {runs.map((r, i) => (
                  <RunRow
                    key={r.id}
                    r={r}
                    number={runs.slice(0, i + 1).filter((x) => x.side === r.side).length}
                    slug={slug}
                  />
                ))}
              </Stack>
            </CollapsibleContent>
          </>
        )}
      </Stack>
    </Collapsible>
  );
}

/** What differs between the two versions, with the instructions as a diff on request. */
function Changes({ trial }: { trial: EvalTrial }) {
  const [open, setOpen] = useState(false);
  const details = trial.changes.filter(hasDetails);
  return (
    <TabSection title="What differs">
      <Collapsible open={open} onOpenChange={setOpen}>
        <Stack gap="snug">
          {trial.changes.length === 0 && (
            <Text size="supporting">Nothing. Both versions are the same.</Text>
          )}
          {trial.changes.map((change) => (
            <Text key={change.field} size="supporting" style={WRAP}>
              {changeWords(change)}
            </Text>
          ))}
          {details.length > 0 && (
            <>
              <Stack direction="horizontal">
                <CollapsibleTrigger asChild>
                  <Button variant="outline" size="sm">
                    {open ? 'Hide the instructions' : 'Show how the instructions changed'}
                    <Icon name={open ? 'chevron-up' : 'chevron-down'} size="2xs" />
                  </Button>
                </CollapsibleTrigger>
              </Stack>
              <CollapsibleContent>
                <ConfigChangeDetails changes={details} />
              </CollapsibleContent>
            </>
          )}
        </Stack>
      </Collapsible>
    </TabSection>
  );
}

function Loading() {
  return (
    <Card>
      <Stack gap="none" role="status" aria-label="Loading the comparison" aria-busy="true">
        {Array.from({ length: 4 }, (_, i) => (
          <Stack key={i} justify="center" gap="snug" padding="comfortable" style={{ height: 76 }}>
            <Skeleton shape="line" width="third" size="sm" />
            <Skeleton shape="line" width="half" size="xs" />
          </Stack>
        ))}
      </Stack>
    </Card>
  );
}

/** The word for the state or verdict, and the sentence that says what it means. */
function Verdict({ trial }: { trial: EvalTrial }) {
  const words = trialWords(trial);
  return (
    <Stack gap="snug" role="status">
      <Stack direction="horizontal" align="center" gap="snug" wrap>
        <Heading variant="subsection" asChild>
          <Stack role="heading" aria-level={2}>
            Comparison
          </Stack>
        </Heading>
        <Badge variant={words.tone}>{words.label}</Badge>
      </Stack>
      <Stack maxWidth="document">
        <Text size="supporting" style={WRAP}>
          {words.sentence}
        </Text>
      </Stack>
    </Stack>
  );
}

export function EvalTrialView({
  id,
  agentTypeId,
  slug,
  evals,
  onBack,
  onChanged,
  onApplied,
}: {
  id: string;
  agentTypeId: string;
  slug: string;
  evals: EvalsResponse;
  onBack: () => void;
  /** The comparison was stopped, so the list behind it is out of date. */
  onChanged: () => void;
  /** The agent works like the new version now. */
  onApplied: () => void;
}) {
  const {
    data: trial,
    error,
    loading,
    reload,
    retry,
  } = useReadWhile<EvalTrial>(ApiRoute.evalTrials.detail(id), isOpen);
  const [stopping, setStopping] = useState(false);
  const [stopError, setStopError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [applying, setApplying] = useState(false);

  async function stop() {
    setBusy(true);
    setStopError(null);
    const res = await stopTrial(id);
    setBusy(false);
    if (!res.ok && res.status !== 409) return setStopError(evalFailure(res));
    // A 409 says that it ended by itself in the meantime.
    setStopping(false);
    void reload();
    onChanged();
  }

  const back = (
    <Stack direction="horizontal">
      <Button variant="ghost" size="sm" onClick={onBack}>
        <Icon name="arrow-left" size="xs" />
        All evals
      </Button>
    </Stack>
  );
  if (!trial)
    return (
      <Stack gap="comfortable">
        {back}
        {loading ? (
          <Loading />
        ) : (
          <Stack role="alert">
            <EmptyState
              icon="triangle-alert"
              title="The comparison did not load"
              description={error ?? 'Something went wrong.'}
              action={
                <Button variant="outline" size="sm" onClick={retry}>
                  Try again
                </Button>
              }
            />
          </Stack>
        )}
      </Stack>
    );

  const open = isOpen(trial);
  const done = trial.state === 'done';
  const inUse = sameVersion(evals.now, trial.after);
  const moved = !inUse && !sameVersion(evals.now, trial.before);
  const reused = Object.values(trial.reused ?? {}).some((n) => n > 0);
  return (
    <Stack gap="comfortable" minWidth="none">
      {back}
      {error && <Alert variant="error">{`This may be out of date. ${error}`}</Alert>}
      <Stack
        direction={{ base: 'vertical', lg: 'horizontal' }}
        justify="between"
        gap="comfortable"
        minWidth="none"
      >
        <Verdict trial={trial} />
        {evals.can_write && (open || (done && evals.can_apply && !inUse)) && (
          <Stack direction="horizontal" align="start" shrink>
            {open ? (
              <Button variant="outline" size="sm" onClick={() => setStopping(true)}>
                Stop
              </Button>
            ) : (
              <Button variant="outline" size="sm" onClick={() => setApplying(true)}>
                Use the new version
              </Button>
            )}
          </Stack>
        )}
      </Stack>
      {done && inUse && (
        <Text size="caption" color="muted">
          The agent works like the new version now.
        </Text>
      )}
      {moved && (
        <Callout variant="warning">
          <Text size="supporting">
            The agent was changed after this comparison began, so “present version” is how it worked
            then.
          </Text>
        </Callout>
      )}
      {done && !inUse && evals.can_write && !evals.can_apply && (
        <Text size="caption" color="muted">
          This agent is changed in its file or repository, so the new version is written there.
        </Text>
      )}
      <Stack maxWidth="card">
        <FactList
          facts={[
            {
              label: 'Spent',
              value: `${fmtUsd(trial.spent_usd)} of ${fmtUsd(trial.limit_usd)}`,
            },
            { label: 'Runs', value: String(trial.runs) },
            { label: 'Began', value: <LocalTime at={trial.created_at} format={fmtDateTime} /> },
            {
              label: 'Memories',
              value: trial.memories.length
                ? `${trial.memories.length} in use when it began, the same for both versions`
                : 'None',
            },
            ...(trial.grader_model
              ? [{ label: 'Questions asked of', value: trial.grader_model, mono: true }]
              : []),
          ]}
        />
      </Stack>
      <Changes trial={trial} />
      <TabSection
        title="Cases"
        {...(reused && {
          aside: 'Results of the present version from the last seven days are used again.',
        })}
      >
        <Card>
          <List separator>
            {trial.cases.map((c) => (
              <ListItem key={c.id}>
                <CaseRow trial={trial} id={c.id} name={c.name} slug={slug} />
              </ListItem>
            ))}
          </List>
        </Card>
      </TabSection>
      <ConfirmDialog
        open={stopping}
        title="Stop this comparison?"
        description="It then says nothing about the new version. What it spent is spent, and finished runs of the present version are used again."
        confirmLabel="Stop comparison"
        confirming={busy}
        error={stopError}
        onConfirm={() => void stop()}
        onClose={() => {
          setStopping(false);
          setStopError(null);
        }}
      />
      {applying && (
        <EvalApplyDialog
          agentTypeId={agentTypeId}
          trial={trial}
          evals={evals}
          onClose={() => setApplying(false)}
          onApplied={() => {
            setApplying(false);
            onApplied();
          }}
        />
      )}
    </Stack>
  );
}
