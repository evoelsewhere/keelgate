'use client';

/**
 * @tier 3 · agents/[slug]-scoped. The Overview tab's Access card: the models, connections, MCP
 * tools and hosts the agent may use, its environments' connections and hosts included.
 */

import { Button, Card, CardContent, CardHeader, SectionLabel, Stack, Text } from '@keelgate/hades';
import type { EffectiveAccess } from '@keelgate/shared/api';
import { scopesByKind } from '../../_lib/access';
import type { AgentTypeRow } from '../../_types';
import { useEffectiveAccess } from '../_hooks/use-effective-access';

/**
 * A scope, action or host on one chip that wraps after a ":" or a "." where it is wider than the
 * card. Each part is a box of its own, so copying the text gives it without added characters.
 */
function Tag({ text }: { text: string }) {
  const parts = text.split(/(?<=[:.])/);
  return (
    <Stack
      direction="horizontal"
      wrap
      gap="none"
      maxWidth="full"
      title={text}
      style={{
        borderRadius: 'var(--radius-sm)',
        background: 'color-mix(in srgb, var(--color-foreground) 5%, transparent)',
        padding: '1px 6px',
      }}
    >
      {parts.map((part, i) => (
        <Text
          key={i}
          as="span"
          mono
          size="caption"
          style={{ display: 'inline-block', overflowWrap: 'anywhere' }}
        >
          {part}
        </Text>
      ))}
    </Stack>
  );
}

function Tags({ items }: { items: string[] }) {
  return (
    <Stack direction="horizontal" align="start" gap="tight" wrap>
      {items.map((item) => (
        <Tag key={item} text={item} />
      ))}
    </Stack>
  );
}

function Group({ label, children }: { label: string; children: React.ReactNode }) {
  return (
    <Stack gap="tight">
      <SectionLabel>{label}</SectionLabel>
      {children}
    </Stack>
  );
}

const ScopeGroup = ({ label, scopes }: { label: string; scopes: string[] }) =>
  scopes.length > 0 && (
    <Group label={label}>
      <Tags items={scopes} />
    </Group>
  );

/** Each connection with its actions and the repositories it is held to. */
function Connections({ access }: { access: EffectiveAccess }) {
  if (access.connectors.length === 0) return null;
  const onGitHub = (connection: string) =>
    access.connector_egress.some((e) => e.connection === connection && e.adapter === 'github_app');
  return (
    <Group label="Connections">
      <Stack gap="snug">
        {access.connectors.map(({ connection, actions, resources = [] }) => (
          <Stack key={connection} gap="tight">
            <Text size="supporting" weight="emphasis" style={{ overflowWrap: 'anywhere' }}>
              {connection}
            </Text>
            {actions.length > 0 ? (
              <Tags items={actions} />
            ) : (
              <Text size="caption" color="muted">
                No actions
              </Text>
            )}
            {resources.length > 0 ? (
              <Text size="caption" color="muted" style={{ overflowWrap: 'anywhere' }}>
                Only {resources.join(', ')}
              </Text>
            ) : (
              onGitHub(connection) && (
                <Text size="caption" color="muted">
                  Every repository the connection reaches
                </Text>
              )
            )}
          </Stack>
        ))}
      </Stack>
    </Group>
  );
}

function Network({ access }: { access: EffectiveAccess }) {
  return (
    <Group label="Network">
      {access.open || access.hosts.length === 0 ? (
        <Text size="supporting">{access.open ? 'Any host' : 'No direct network access'}</Text>
      ) : (
        <Tags items={access.hosts} />
      )}
      {access.environments.length > 0 && (
        <Text size="caption" color="muted">
          Runs in {access.environments.map((e) => e.name).join(', ')}
        </Text>
      )}
    </Group>
  );
}

const reachesNothing = (access: EffectiveAccess) =>
  !access.open && access.hosts.length === 0 && access.connectors.length === 0;

/** What the agent may access, by what it opens; `onAdd` is given to a person who may change it. */
export function AccessCard({ agent, onAdd }: { agent: AgentTypeRow; onAdd?: () => void }) {
  const { access, failed, retry } = useEffectiveAccess(agent);
  const { models, mcpTools, other } = scopesByKind([...agent.grantScopes, ...agent.mcpTools]);
  const noScopes = models.length + mcpTools.length + other.length === 0;

  return (
    <Card plain column>
      <CardHeader compact title="Access" divider />
      <CardContent padded>
        {access && noScopes && reachesNothing(access) ? (
          <Stack gap="snug" align="start">
            <Text size="supporting" color="muted">
              This agent has no access yet
            </Text>
            {onAdd && (
              <Button variant="outline" size="sm" onClick={onAdd}>
                Add access
              </Button>
            )}
          </Stack>
        ) : (
          <Stack gap="cozy">
            <ScopeGroup label="Models" scopes={models} />
            {access && <Connections access={access} />}
            <ScopeGroup label="MCP tools" scopes={mcpTools} />
            {access && <Network access={access} />}
            <ScopeGroup label="Other" scopes={other} />
            {/* The scopes above are the agent's own record, so the card says what is missing. */}
            {!access &&
              (failed ? (
                <Stack gap="snug" align="start" role="alert">
                  <Text size="supporting" color="muted">
                    Connections and network access did not load.
                  </Text>
                  <Button variant="outline" size="sm" onClick={retry}>
                    Try again
                  </Button>
                </Stack>
              ) : (
                <Stack role="status">
                  <Text size="supporting" color="muted">
                    Loading connections and network access…
                  </Text>
                </Stack>
              ))}
          </Stack>
        )}
      </CardContent>
    </Card>
  );
}
