'use client';

/**
 * @tier 3 — environments-scoped. What the setup script of an environment did, one row for each
 * agent, and clearing what it kept.
 */

import { useEffect, useState } from 'react';
import NextLink from 'next/link';
import {
  Anchor,
  Button,
  ConfirmDialog,
  SectionLabel,
  Stack,
  StatusDot,
  Text,
} from '@keelgate/hades';
import type { StatusDotProps } from '@keelgate/hades';
import type { AgentType, SetupResult } from '@keelgate/shared/api';
import { LocalTime } from '@keelgate/components/local-time';
import { ScriptOutput } from '@keelgate/components/script-output';
import { APP_ROUTES } from '@keelgate/lib/routing/routes';
import { fmtDateTime } from '@keelgate/utils/format';
import {
  clearSetupResults,
  fetchAgentsById,
  fetchSetupResults,
} from '../_services/environments-api';
import { fmtSeconds, setupOutcome } from '@keelgate/lib/sandbox-setup';
import type { EnvironmentRow } from '../_types';
import { formatBytes } from './environment-size';

const DOT: Record<SetupResult['status'], NonNullable<StatusDotProps['status']>> = {
  running: 'pending',
  ready: 'healthy',
  failed: 'error',
  unsaved: 'degraded',
};

const WORDS: Record<SetupResult['status'], string> = {
  running: 'Running',
  ready: 'Ready',
  failed: 'Failed',
  unsaved: 'Ran, not kept',
};

function Row({ result, agent }: { result: SetupResult; agent: AgentType | undefined }) {
  const failed = result.status === 'failed' || result.status === 'unsaved';
  const name = agent?.name ?? `Agent ${result.agent_type_id.slice(0, 8)}`;
  return (
    <Stack
      gap="tight"
      paddingBlock="snug"
      data-status={result.status}
      style={{ borderBottom: '1px solid var(--color-border-subtle)' }}
    >
      <Stack direction="horizontal" align="center" justify="between" gap="snug" wrap>
        {agent ? (
          <Anchor asChild size="sm">
            <NextLink href={APP_ROUTES.agents.detail(agent.slug)}>{name}</NextLink>
          </Anchor>
        ) : (
          <Text as="span" size="supporting">
            {name}
          </Text>
        )}
        <Stack direction="horizontal" align="center" gap="tight">
          <StatusDot status={DOT[result.status]} size="sm" />
          <Text as="span" size="caption" color="muted">
            {result.status === 'failed' ? setupOutcome(result.exit_code) : WORDS[result.status]}
          </Text>
        </Stack>
      </Stack>
      <Text size="micro" color="subtle" tabular>
        <LocalTime at={result.ran_at} format={fmtDateTime} />
        {result.status !== 'running' && ` · took ${fmtSeconds(result.duration_seconds)}`}
        {result.size_bytes > 0 && ` · ${formatBytes(result.size_bytes)} kept`}
        {result.expires_at && (
          <>
            {' · used until '}
            <LocalTime at={result.expires_at} format={fmtDateTime} />
          </>
        )}
      </Text>
      {failed &&
        (result.output ? (
          <ScriptOutput text={result.output} />
        ) : (
          <Text size="caption" color="subtle">
            {agent?.identity_mode === 'delegated'
              ? 'Output is hidden: this agent acts for a person, and only that person’s run shows it.'
              : result.output_hidden
                ? 'Output is hidden: you may not see the runs of this agent.'
                : 'No output to show.'}
          </Text>
        ))}
    </Stack>
  );
}

export function SetupResults({
  environment,
  canClear,
}: {
  environment: EnvironmentRow;
  canClear: boolean;
}) {
  const [results, setResults] = useState<SetupResult[] | null>(null);
  const [agents, setAgents] = useState<Map<string, AgentType>>(new Map());
  const [error, setError] = useState<string | null>(null);
  const [asking, setAsking] = useState(false);
  const [clearing, setClearing] = useState(false);
  const [clearError, setClearError] = useState<string | null>(null);

  useEffect(() => {
    let current = true;
    void fetchSetupResults(environment.id).then((res) => {
      if (!current) return;
      setResults(res.results);
      setError(res.error);
    });
    void fetchAgentsById().then((map) => current && setAgents(map));
    return () => {
      current = false;
    };
  }, [environment.id]);

  async function clear() {
    setClearing(true);
    const res = await clearSetupResults(environment.id);
    setClearing(false);
    setClearError(res.error);
    if (res.error) return;
    setAsking(false);
    setResults([]);
  }

  // An environment without a script and without results has nothing to say here.
  const script = Boolean(environment.setupScript);
  if (!script && (results === null || results.length === 0)) return null;

  return (
    <Stack gap="snug">
      <Stack direction="horizontal" align="center" justify="between" gap="snug">
        <SectionLabel>Setup results</SectionLabel>
        {canClear && results !== null && results.length > 0 && (
          <Button variant="ghost" size="xs" onClick={() => setAsking(true)}>
            Clear results
          </Button>
        )}
      </Stack>
      {error ? (
        <Text size="caption" color="muted" role="alert">
          Setup results did not load. {error}
        </Text>
      ) : results === null ? (
        <Text size="caption" color="muted" role="status">
          Loading setup results.
        </Text>
      ) : results.length === 0 ? (
        <Text size="caption" color="muted" role="status">
          Nothing is kept. The script runs on the next run of each agent.
        </Text>
      ) : (
        <Stack gap="none">
          {results.map((result) => (
            <Row key={result.run_id} result={result} agent={agents.get(result.agent_type_id)} />
          ))}
        </Stack>
      )}
      <ConfirmDialog
        open={asking}
        title="Clear the setup results?"
        description="What the script prepared is deleted. It runs again on the next run of each agent."
        confirmLabel="Clear results"
        confirming={clearing}
        error={clearError}
        onConfirm={() => void clear()}
        onClose={() => {
          setAsking(false);
          setClearError(null);
        }}
      />
    </Stack>
  );
}
