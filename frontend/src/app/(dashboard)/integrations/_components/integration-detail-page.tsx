'use client';

/**
 * @tier 3 — integrations-scoped. One integration: whether it works and what to do if not, what
 * uses it, and the people who have linked an account. One created in the console can be changed
 * here; one declared in a file cannot.
 */

import { useState } from 'react';
import Link from 'next/link';
import { useRouter } from 'next/navigation';
import { Alert, Anchor, Button, EmptyState, Skeleton, Stack, Text } from '@keelgate/hades';
import { ACCOUNT_KIND, PageHeader, ProviderLogo } from '@keelgate/components';
import type { PageFact } from '@keelgate/components';
import { loadErrorMessage } from '@keelgate/lib/load-error';
import { APP_ROUTES, CONNECTION_PARAM } from '@keelgate/lib/routing';
import { useBrand } from '@keelgate/theme/brand-provider';
import type { Integration } from '@keelgate/shared/api';
import { fmtDate } from '@keelgate/utils';
import { useHasScope, useTenantLocked } from '../../_components/permissions-provider';
import { useIntegration } from '../_hooks/use-integration';
import { faultVariant } from '../_types';
import { DisconnectDialog } from './disconnect-dialog';
import { EditIntegrationDialog } from './edit-integration-dialog';
import { faultWords } from './fault-words';
import { IntegrationPeopleTab } from './integration-people-tab';
import { IntegrationStatus } from './integration-status';
import { ReplaceCredentialDialog, type CredentialKind } from './replace-credential-dialog';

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

function externalFact(label: string, href: string, words: string): PageFact {
  return {
    label,
    value: (
      <Anchor href={href} target="_blank" rel="noopener noreferrer">
        {words}
      </Anchor>
    ),
  };
}

/** Where the integration is managed. */
function originOf({ console: settings, repository }: Integration): PageFact[] {
  if (!settings) {
    return [
      {
        label: 'Managed',
        value: repository ? `Managed in files, in ${repository}` : 'Managed in files',
      },
    ];
  }
  return [
    { label: 'Managed', value: `Added in the console on ${fmtDate(settings.created_at)}` },
    {
      label: 'Credentials',
      value: `Credentials changed ${fmtDate(settings.credential_updated_at)}`,
    },
    externalFact('App', settings.settings_url, 'App settings on GitHub'),
    externalFact('Repositories', settings.installation_url, 'Choose repositories on GitHub'),
  ];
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
    ...originOf(integration),
  ];
}

type Change = 'edit' | 'disconnect' | CredentialKind;

export function IntegrationDetailPage({ name }: { name: string }) {
  const router = useRouter();
  const { productName } = useBrand();
  const { load, setIntegration, retry, stillConnecting } = useIntegration(name);
  const canWrite = useHasScope('platform:integrations:write');
  const locked = useTenantLocked();
  const [change, setChange] = useState<Change | null>(null);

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
            <Button variant="outline" onClick={retry}>
              Try again
            </Button>
          }
        />
      </Stack>
    );
  }

  const integration = load.data;
  const words = faultWords(integration);
  const settings = integration.source === 'console' ? integration.console : undefined;
  const changeable = canWrite && !locked && settings !== undefined;
  const close = () => setChange(null);
  const saved = (next: Integration) => {
    close();
    void setIntegration(next);
  };
  const stale = () => void setIntegration();

  return (
    <Stack gap="comfortable">
      <PageHeader
        title={integration.display_name}
        leading={<ProviderLogo provider={integration.provider} size="lg" />}
        status={<IntegrationStatus integration={integration} />}
        description={ACCOUNT_KIND[integration.provider]}
        facts={factsOf(integration)}
        {...(changeable && {
          actions: (
            <>
              <Button variant="outline" size="sm" onClick={() => setChange('edit')}>
                Edit
              </Button>
              <Button variant="outline" size="sm" onClick={() => setChange('private_key')}>
                Replace private key
              </Button>
              <Button variant="outline" size="sm" onClick={() => setChange('webhook_secret')}>
                Replace webhook secret
              </Button>
              <Button variant="ghost" size="sm" onClick={() => setChange('disconnect')}>
                Disconnect
              </Button>
            </>
          ),
        })}
      />

      {integration.state === 'connecting' && !integration.fault && (
        <Alert variant="info">
          <Text size="supporting">
            {stillConnecting
              ? 'This is taking longer than usual. Reload this page in a few minutes to check again.'
              : `${productName} is setting this up. Events and tools work in a moment, and this page updates by itself.`}
          </Text>
        </Alert>
      )}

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

      {changeable && change === 'edit' && (
        <EditIntegrationDialog
          name={integration.name}
          displayName={integration.display_name}
          settings={settings}
          onClose={close}
          onSaved={saved}
          onStale={stale}
        />
      )}
      {changeable && (change === 'private_key' || change === 'webhook_secret') && (
        <ReplaceCredentialDialog
          kind={change}
          name={integration.name}
          version={settings.version}
          settingsUrl={settings.settings_url}
          onClose={close}
          onSaved={saved}
          onStale={stale}
        />
      )}
      {changeable && change === 'disconnect' && (
        <DisconnectDialog
          integration={integration}
          settingsUrl={settings.settings_url}
          onClose={close}
          onDisconnected={() => router.push(APP_ROUTES.integrations.list)}
        />
      )}
    </Stack>
  );
}
