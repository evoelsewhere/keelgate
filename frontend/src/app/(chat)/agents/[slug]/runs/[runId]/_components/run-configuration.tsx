'use client';

/**
 * @tier 3 · run-page-scoped. The run rail's Configuration section: the harness and model the run was
 * started with, and what is different from the version its agent's runs had before.
 */

import { Stack, Text } from '@keelgate/hades';
import { useTimeZone } from '@keelgate/components';
import { ConfigChangeDetails } from '@keelgate/app/(dashboard)/agents/_components/config-change-details';
import {
  changeWords,
  effortLabel,
  hasDetails,
} from '@keelgate/app/(dashboard)/agents/_lib/config-changes';
import { ApiRoute } from '@keelgate/lib/routing/api-routes';
import type { RunConfiguration } from '@keelgate/shared/api';
import { fmtDate } from '@keelgate/utils';
import { harnessLabel } from '../_lib/run-view';
import { useRunRead } from '../_hooks/use-run-read';
import { RailMore } from './rail-more';

function Changes({
  before,
  kept,
}: {
  before: NonNullable<RunConfiguration['before']>;
  /** Whether what this run was started with is known. */
  kept: boolean;
}) {
  const date = fmtDate(before.last_run_at, useTimeZone());
  if (!before.comparable)
    return (
      <Text size="caption" color="muted">
        {kept
          ? `The version before it, last used on ${date}, was not kept, so what changed is not known.`
          : `So what changed since the version last used on ${date} is not known.`}
      </Text>
    );
  return (
    <Stack gap="snug">
      <Text size="caption" color="muted">
        Changed since the version last used on {date}:
      </Text>
      {before.changes.map((change) => (
        <Text key={change.field} size="caption" style={{ overflowWrap: 'anywhere' }}>
          {changeWords(change)}
        </Text>
      ))}
      {before.changes.some(hasDetails) && (
        <RailMore
          label="Show what changed"
          title="What changed"
          description={`This run compared with the version last used on ${date}.`}
        >
          <ConfigChangeDetails changes={before.changes} />
        </RailMore>
      )}
    </Stack>
  );
}

/** Nothing for a run without a configuration and for a reader who may not read its agent. */
export function RailConfiguration({ runId }: { runId: string }) {
  const { data: c } = useRunRead<RunConfiguration>(ApiRoute.runs.configuration(runId));
  if (!c) return null;
  const facts = [
    c.framework && harnessLabel(c.framework),
    c.model,
    c.reasoning_effort && `${effortLabel(c.reasoning_effort)} effort`,
  ].filter(Boolean);
  return (
    <Stack gap="cozy" role="region" aria-label="Configuration">
      <Text size="caption" color="subtle">
        Configuration
      </Text>
      <Text size="supporting" style={{ overflowWrap: 'anywhere' }}>
        {c.kept ? facts.join(', ') : 'What this run was started with was not kept.'}
      </Text>
      {c.before ? (
        <Changes before={c.before} kept={c.kept} />
      ) : (
        <Text size="caption" color="muted">
          This was the first version of the agent.
        </Text>
      )}
    </Stack>
  );
}
