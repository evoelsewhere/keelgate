'use client';

/**
 * @tier 3 · agents/[slug]-scoped. The Versions tab: what the agent's runs were started with, the
 * version used last first, what changed each time, and the way back to an earlier one.
 */

import { useState } from 'react';
import {
  Alert,
  Badge,
  Button,
  Card,
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
  EmptyState,
  Icon,
  List,
  ListItem,
  Skeleton,
  Stack,
  Text,
} from '@keelgate/hades';
import { LocalTime, ManagedInGitNotice, TimeAgo, useTimeZone } from '@keelgate/components';
import { ApiRoute } from '@keelgate/lib/routing/api-routes';
import type {
  AgentConfiguration,
  AgentConfigurationsResponse,
  EvalsResponse,
} from '@keelgate/shared/api';
import { fmtDate, plural } from '@keelgate/utils';
import { useTenantLocked } from '../../../_components/permissions-provider';
import { ConfigChangeDetails } from '../../_components/config-change-details';
import { useRead } from '../../_hooks/use-read';
import { changeWords, hasDetails } from '../../_lib/config-changes';
import type { EvalsView } from './agent-evals';
import { EvalNotice } from './eval-gate';
import { RestoreVersionDialog } from './restore-version-dialog';

/** The agent the tab is about, as far as the tab needs it. */
interface VersionedAgent {
  id: string;
  declared: boolean;
  repository?: string;
}

function Title({ version }: { version: AgentConfiguration }) {
  const line = (text: string) => (
    <Text key={text} size="supporting" weight="emphasis" style={{ overflowWrap: 'anywhere' }}>
      {text}
    </Text>
  );
  if (version.first) return line('First version');
  if (!version.comparable) return line('What changed is not known');
  return <Stack gap="none">{version.changes.map((c) => line(changeWords(c)))}</Stack>;
}

/** Why something of the version is missing, or null. */
function missing(version: AgentConfiguration): string | null {
  if (!version.kept)
    return 'What this version held was not kept, so it cannot be shown or used again.';
  if (!version.comparable && !version.first) return 'What the version before it held was not kept.';
  return null;
}

function VersionRow({
  version,
  current,
  onCompare,
  onRestore,
}: {
  version: AgentConfiguration;
  /** The one version that is marked as in use. */
  current: boolean;
  /** Absent when the version cannot be tried. */
  onCompare?: () => void;
  /** Absent when the version cannot be used again. */
  onRestore?: () => void;
}) {
  const [open, setOpen] = useState(false);
  const details = version.changes.filter(hasDetails);
  const why = missing(version);
  const words = version.first ? 'First version' : version.changes.map(changeWords).join(', ');
  return (
    <Collapsible open={open} onOpenChange={setOpen}>
      <Stack gap="snug" paddingInline="comfortable" paddingBlock="comfortable" minWidth="none">
        <Stack
          direction={{ base: 'vertical', md: 'horizontal' }}
          justify="between"
          gap={{ base: 'snug', md: 'comfortable' }}
        >
          <Stack gap="snug" grow minWidth="none">
            <Title version={version} />
            <Stack direction="horizontal" align="center" gap="snug" wrap>
              {current && (
                <Badge variant="healthy" size="sm">
                  In use
                </Badge>
              )}
              <Text size="caption" color="muted" tabular style={{ overflowWrap: 'anywhere' }}>
                Last used <TimeAgo at={version.last_run_at} />,{' '}
                {plural(version.runs, 'run', 'runs')}
                {version.model && `, ${version.model}`}
              </Text>
            </Stack>
            {why && (
              <Text size="caption" color="muted">
                {why}
              </Text>
            )}
          </Stack>
          {(details.length > 0 || onCompare || onRestore) && (
            <Stack direction="horizontal" align="start" gap="snug" wrap>
              {details.length > 0 && (
                <CollapsibleTrigger asChild>
                  <Button
                    variant="ghost"
                    size="sm"
                    aria-label={`${open ? 'Hide' : 'Show'} changes: ${words}`}
                  >
                    {open ? 'Hide changes' : 'Show changes'}
                    <Icon name={open ? 'chevron-up' : 'chevron-down'} size="2xs" />
                  </Button>
                </CollapsibleTrigger>
              )}
              {onCompare && (
                <Button
                  variant="ghost"
                  size="sm"
                  aria-label={`Compare with this version: ${words || 'changes not known'}`}
                  onClick={onCompare}
                >
                  Compare with this version
                </Button>
              )}
              {onRestore && (
                <Button
                  variant="outline"
                  size="sm"
                  aria-label={`Use this version again: ${words || 'changes not known'}`}
                  onClick={onRestore}
                >
                  Use this version again
                </Button>
              )}
            </Stack>
          )}
        </Stack>
        <CollapsibleContent>
          <Stack gap="comfortable" paddingTop="snug">
            <Text size="caption" color="muted">
              First used <LocalTime at={version.first_run_at} />. Compared with the version before
              it.
            </Text>
            <ConfigChangeDetails changes={details} />
          </Stack>
        </CollapsibleContent>
      </Stack>
    </Collapsible>
  );
}

function Loading() {
  return (
    <Card>
      <Stack gap="none" role="status" aria-label="Loading versions" aria-busy="true">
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

/** Says why no version can be used again here. */
function NotHere({ agent }: { agent: VersionedAgent }) {
  const locked = useTenantLocked();
  if (agent.declared || locked)
    return (
      <ManagedInGitNotice
        declared={agent.declared}
        {...(agent.repository && { repository: agent.repository })}
      >
        {' '}
        An earlier version is brought back there too.
      </ManagedInGitNotice>
    );
  return (
    <Text size="caption" color="muted">
      You can read the versions. To use one again you need permission to change this agent.
    </Text>
  );
}

export function AgentVersionsTab({
  agent,
  onRestored,
  onEvals,
}: {
  agent: VersionedAgent;
  /** The agent has changed and is to be read again. */
  onRestored: () => void;
  /** Goes to the Evals tab, and with a version to the form that compares with it. */
  onEvals: (view: EvalsView) => void;
}) {
  const { data, error, loading, reload, retry } = useRead<AgentConfigurationsResponse>(
    ApiRoute.agentTypes.configurations(agent.id),
  );
  // Whether the agent can be tried and what a comparison said of the present version. Without an
  // answer the tab leaves both out.
  const evals = useRead<EvalsResponse>(ApiRoute.agentTypes.evals(agent.id));
  const mayCompare = evals.data?.can_write && evals.data.can_try;
  const [restoring, setRestoring] = useState<AgentConfiguration | null>(null);
  const timeZone = useTimeZone();

  if (loading) return <Loading />;
  if (!data)
    return (
      <Stack role="alert">
        <EmptyState
          icon="triangle-alert"
          title="Versions did not load"
          description={error ?? 'Something went wrong.'}
          action={
            <Button variant="outline" size="sm" onClick={retry}>
              Try again
            </Button>
          }
        />
      </Stack>
    );
  const versions = data.configurations;
  if (versions.length === 0)
    return (
      <EmptyState
        icon="clock"
        title="No versions yet"
        description="A version is kept each time a run starts with other instructions, another model or other access than the run before."
      />
    );
  // Two versions may differ only in what a restore leaves alone, and then both work like the agent.
  const current = versions.find((v) => v.in_use)?.digest;
  return (
    <Stack gap="comfortable">
      {error && <Alert variant="error">{`This may be out of date. ${error}`}</Alert>}
      <EvalNotice evals={evals.data} onOpen={() => onEvals({})} />
      {!data.can_restore && <NotHere agent={agent} />}
      {current === undefined && versions[0]?.kept && (
        <Text size="caption" color="muted">
          The agent was changed after its last run. The change shows here once a run has started
          with it.
        </Text>
      )}
      <Card>
        <List separator>
          {versions.map((version) => (
            <ListItem key={version.digest}>
              <VersionRow
                version={version}
                current={version.digest === current}
                {...(mayCompare &&
                  version.kept &&
                  !version.in_use && { onCompare: () => onEvals({ compare: version.digest }) })}
                {...(data.can_restore &&
                  version.kept &&
                  !version.in_use && { onRestore: () => setRestoring(version) })}
              />
            </ListItem>
          ))}
        </List>
      </Card>
      {versions.length >= data.limit && (
        <Text size="caption" color="muted">
          The {data.limit} versions used last are shown.
        </Text>
      )}
      {restoring && (
        <RestoreVersionDialog
          agentTypeId={agent.id}
          digest={restoring.digest}
          used={fmtDate(restoring.last_run_at, timeZone)}
          onClose={() => setRestoring(null)}
          onCompare={() => onEvals({ compare: restoring.digest })}
          onRestored={() => {
            void reload();
            void evals.reload();
            onRestored();
          }}
        />
      )}
    </Stack>
  );
}
