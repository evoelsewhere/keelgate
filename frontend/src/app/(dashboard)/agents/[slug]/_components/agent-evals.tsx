'use client';

/**
 * @tier 3 · agents/[slug]-scoped. The Evals tab: the agent's cases, its comparisons and what holds a
 * new version back, or one comparison once it is opened. The URL holds which.
 */

import { useState } from 'react';
import {
  Alert,
  Badge,
  Button,
  Card,
  EmptyState,
  Icon,
  Skeleton,
  Stack,
  Text,
} from '@keelgate/hades';
import { RecordCard, RecordCardList, TimeAgo } from '@keelgate/components';
import { ApiRoute } from '@keelgate/lib/routing/api-routes';
import type { EvalsResponse, EvalTrial } from '@keelgate/shared/api';
import { fmtUsd } from '@keelgate/utils';
import { TabSection } from '../../_components/tab-section';
import { useReadWhile } from '../../_hooks/use-read-while';
import { changeWords } from '../../_lib/config-changes';
import { isOpen, trialWords } from '../../_lib/eval-words';
import { EvalCases } from './eval-cases';
import { EvalCompareForm } from './eval-compare-form';
import { EvalGateSetting, EvalNotice } from './eval-gate';
import { EvalTrialView } from './eval-trial';

/** The part of the Evals tab that its URL names. */
export interface EvalsView {
  /** The open comparison. */
  trial?: string | undefined;
  /** The earlier version the compare form opens with. */
  compare?: string | undefined;
}

/** A folder is being made or a comparison is open, so the answer changes by itself. */
const changing = (evals: EvalsResponse) =>
  evals.cases.some((c) => c.folder === 'waiting' || c.folder === 'running') ||
  evals.trials.some(isOpen);

function Loading() {
  return (
    <Card>
      <Stack gap="none" role="status" aria-label="Loading evals" aria-busy="true">
        {Array.from({ length: 3 }, (_, i) => (
          <Stack key={i} justify="center" gap="snug" padding="comfortable" style={{ height: 104 }}>
            <Skeleton shape="line" width="half" size="sm" />
            <Skeleton shape="line" width="third" size="xs" />
            <Skeleton shape="line" width="two-thirds" size="xs" />
          </Stack>
        ))}
      </Stack>
    </Card>
  );
}

function TrialCard({ trial, onOpen }: { trial: EvalTrial; onOpen: () => void }) {
  const words = trialWords(trial);
  const what = trial.changes.map(changeWords).join(', ') || 'Nothing differs';
  return (
    <RecordCard
      title={what}
      subtitle={
        <Text size="caption" color="muted" style={{ overflowWrap: 'anywhere', lineHeight: 1.5 }}>
          {words.sentence}
        </Text>
      }
      trailing={
        <Badge variant={words.tone} size="sm">
          {words.label}
        </Badge>
      }
      fields={[
        { label: 'Runs', value: trial.runs },
        { label: 'Spent', value: `${fmtUsd(trial.spent_usd)} of ${fmtUsd(trial.limit_usd)}` },
        {
          label: 'Began',
          value: (
            <Text as="span" size="caption">
              <TimeAgo at={trial.created_at} />
            </Text>
          ),
        },
      ]}
      onClick={onOpen}
      label={`Open comparison: ${what}, ${words.label}`}
    />
  );
}

function Comparisons({
  evals,
  onCompare,
  onOpen,
}: {
  evals: EvalsResponse;
  onCompare: () => void;
  onOpen: (id: string) => void;
}) {
  const runs = evals.trials.some(isOpen);
  const ready = evals.cases.some((c) => c.folder === 'ready');
  const mayCompare = evals.can_write && evals.can_try;
  return (
    <TabSection
      title="Comparisons"
      aside={
        runs
          ? 'One runs. The next can begin when it ends.'
          : 'The agent as it works now against another version, on its cases.'
      }
      {...(mayCompare && {
        action: (
          <Button variant="outline" size="sm" disabled={runs || !ready} onClick={onCompare}>
            Compare
          </Button>
        ),
      })}
    >
      {evals.trials.length > 0 ? (
        <RecordCardList>
          {evals.trials.map((trial) => (
            <TrialCard key={trial.id} trial={trial} onOpen={() => onOpen(trial.id)} />
          ))}
        </RecordCardList>
      ) : (
        <Text size="supporting" color="muted">
          {ready ? 'None yet.' : 'None yet. A comparison needs a case that is ready.'}
        </Text>
      )}
    </TabSection>
  );
}

export function AgentEvalsTab({
  agentTypeId,
  slug,
  view,
  onView,
  onApplied,
}: {
  agentTypeId: string;
  slug: string;
  view: EvalsView;
  onView: (view: EvalsView) => void;
  /** The agent works like a tried version now and is to be read again. */
  onApplied: () => void;
}) {
  const { data, error, loading, reload, retry } = useReadWhile<EvalsResponse>(
    ApiRoute.agentTypes.evals(agentTypeId),
    changing,
    10_000,
  );
  const [comparing, setComparing] = useState(false);

  if (loading) return <Loading />;
  if (!data)
    return (
      <Stack role="alert">
        <EmptyState
          icon="triangle-alert"
          title="Evals did not load"
          description={error ?? 'Something went wrong.'}
          action={
            <Button variant="outline" size="sm" onClick={retry}>
              Try again
            </Button>
          }
        />
      </Stack>
    );
  if (view.trial)
    return (
      <EvalTrialView
        key={view.trial}
        id={view.trial}
        agentTypeId={agentTypeId}
        slug={slug}
        evals={data}
        onBack={() => {
          onView({});
          void reload();
        }}
        onChanged={() => void reload()}
        onApplied={() => {
          void reload();
          onApplied();
        }}
      />
    );
  if (!data.can_try && data.cases.length === 0 && data.trials.length === 0)
    return (
      <EmptyState
        icon="flask"
        title="This agent cannot be tried"
        description="It works with the access of the person who starts it, and a trial has no such person. Evals are for agents that act as themselves."
      />
    );

  const formOpen = comparing || view.compare !== undefined;
  const closeForm = () => {
    setComparing(false);
    if (view.compare !== undefined) onView({});
  };
  return (
    <Stack gap="relaxed" minWidth="none">
      {error && <Alert variant="error">{`This may be out of date. ${error}`}</Alert>}
      <EvalNotice evals={data} />
      {!data.can_try && (
        <Alert variant="warning">
          <Icon name="info" size="xs" />
          <Text size="supporting">
            This agent works with the access of the person who starts it, so it cannot be tried.
          </Text>
        </Alert>
      )}
      {!data.can_write && (
        <Text size="caption" color="muted">
          You can read the evals. To change them you need permission to change this agent.
        </Text>
      )}
      <EvalCases evals={data} agentTypeId={agentTypeId} slug={slug} reload={reload} />
      <Comparisons
        evals={data}
        onCompare={() => setComparing(true)}
        onOpen={(trial) => onView({ trial })}
      />
      <EvalGateSetting agentTypeId={agentTypeId} evals={data} reload={reload} />
      {formOpen && data.can_write && data.can_try && (
        <EvalCompareForm
          agentTypeId={agentTypeId}
          evals={data}
          {...(view.compare && { digest: view.compare })}
          onClose={closeForm}
          onBegun={(trial) => {
            setComparing(false);
            onView({ trial: trial.id });
            void reload();
          }}
        />
      )}
    </Stack>
  );
}
