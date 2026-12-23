'use client';

/**
 * @tier 3 — integrations-scoped. One integration: whether it works and what to do if not, what
 * uses it, and the people who have linked an account. Read-only.
 */

import { useState } from 'react';
import Link from 'next/link';
import { Alert, Anchor, Button, EmptyState, Skeleton, Stack, Text } from '@keelgate/hades';
import { ACCOUNT_KIND, PageHeader, ProviderLogo } from '@keelgate/components';
import type { PageFact } from '@keelgate/components';
import { loadErrorMessage } from '@keelgate/lib/load-error';
import { APP_ROUTES, CONNECTION_PARAM } from '@keelgate/lib/routing';
import type { Integration } from '@keelgate/shared/api';
import { useLoad } from '../_hooks/use-load';
import { fetchIntegration } from '../_services/integrations-api';
import { faultVariant } from '../_types';
import { faultWords } from './fault-words';
import { IntegrationPeopleTab } from './integration-people-tab';
import { IntegrationStatus } from './integration-status';

const plural = (n: number, noun: string) =>
  `${n.toLocaleString('en-US')} ${noun}${n === 1 ? '' : 's'}`;

function factLink(label: string, icon: PageFact['icon'], href: string, words: string): PageFact {
  return {
    label,
    ...(icon !== undefined && { icon }),
    value: (
      <Anchor asChild>
        <Link href={href}>{words}</Link>
      </Anchor>
    ),
  };
}

/** What the integration feeds, each a link to it. */
function factsOf(integration: Integration): PageFact[] {
  const { connection, mcp_server: server, trigger_source: source } = integration;
  return [
    ...(connection
      ? [
          factLink(
            'Connection',
            'key',
            APP_ROUTES.integrations.tab('connections', { [CONNECTION_PARAM]: connection }),
            `Connection ${connection}`,
          ),
        ]
      : []),
    ...(server
      ? [
          factLink(
            'MCP server',
            'server',
            APP_ROUTES.mcpGateway.server(server),
            `MCP server ${server}`,
          ),
        ]
      : []),
    factLink(
      'Triggers',
      'zap',
      source ? APP_ROUTES.triggersOnSource(source) : APP_ROUTES.triggers,
      plural(integration.triggers, 'trigger'),
    ),
    factLink('Agents', 'bot', APP_ROUTES.agents.list, plural(integration.agents, 'agent')),
  ];
}

export function IntegrationDetailPage({ name }: { name: string }) {
  const [attempt, setAttempt] = useState(0);
  const load = useLoad(name, fetchIntegration, attempt);

  if (load.status === 'loading') {
    return (
      <Stack gap="comfortable" aria-busy="true">
        <Stack direction="horizontal" align="center" gap="cozy">
          <Skeleton shape="circle" size="lg" />
          <Stack gap="tight" grow>
            <Skeleton shape="line" width="quarter" size="lg" />
            <Skeleton shape="line" width="half" size="xs" />
          </Stack>
        </Stack>
        <Skeleton shape="block" width="full" size="xl" />
      </Stack>
    );
  }

  if (load.status === 'error') {
    const { status } = load.error;
    if (status === 404) {
      return (
        <EmptyState
          icon="triangle-alert"
          title="Integration not found"
          description={`${name} is not an integration in this tenant.`}
        />
      );
    }
    return (
      <Stack role="alert">
        <EmptyState
          icon="triangle-alert"
          title="This integration did not load"
          description={loadErrorMessage(status, 'this integration')}
          action={
            <Button variant="outline" onClick={() => setAttempt((n) => n + 1)}>
              Try again
            </Button>
          }
        />
      </Stack>
    );
  }

  const integration = load.data;
  const words = faultWords(integration);

  return (
    <Stack gap="comfortable">
      <PageHeader
        title={integration.display_name}
        leading={<ProviderLogo provider={integration.provider} size="lg" />}
        status={<IntegrationStatus integration={integration} />}
        description={ACCOUNT_KIND[integration.provider]}
        facts={factsOf(integration)}
      />

      {words && integration.fault && (
        <Alert variant={faultVariant(integration.fault)}>
          <Stack gap="tight" minWidth="none">
            <Text size="supporting" weight="strong">
              {words.title}
            </Text>
            <Text size="supporting" style={{ overflowWrap: 'anywhere' }}>
              {words.body}
            </Text>
          </Stack>
        </Alert>
      )}

      {integration.account_linking.enabled && (
        <IntegrationPeopleTab name={integration.name} provider={integration.provider} />
      )}
    </Stack>
  );
}
