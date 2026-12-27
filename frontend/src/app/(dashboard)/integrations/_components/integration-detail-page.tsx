'use client';

/**
 * @tier 3 — integrations-scoped. One integration: whether it works and what to do if not, what
 * uses it, and the people who have linked an account. One created in the console can be changed
 * here; one declared in a file cannot.
 */

import { useState } from 'react';
import Link from 'next/link';
import { useRouter } from 'next/navigation';
import {
  Alert,
  Anchor,
  Button,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
  EmptyState,
  Icon,
  Skeleton,
  Stack,
  Text,
} from '@keelgate/hades';
import {
  ACCOUNT_KIND,
  PageHeader,
  PROVIDER_LABEL,
  ProviderLogo,
  TimeAgo,
} from '@keelgate/components';
import type { PageFact } from '@keelgate/components';
import { loadErrorMessage } from '@keelgate/lib/load-error';
import { APP_ROUTES, CONNECTION_PARAM } from '@keelgate/lib/routing';
import { useBrand } from '@keelgate/theme/brand-provider';
import type { Integration } from '@keelgate/shared/api';
import { fmtDate } from '@keelgate/utils';
import { useHasScope, useTenantLocked } from '../../_components/permissions-provider';
import { useIntegration } from '../_hooks/use-integration';
import { isFormProvider, PROVIDER_GUIDES } from '../_providers';
import { faultVariant } from '../_types';
import { DisconnectDialog } from './disconnect-dialog';
import { EditIntegrationDialog } from './edit-integration-dialog';
import { faultWords } from './fault-words';
import { FirstEvent } from './first-event';
import { IntegrationPeopleTab } from './integration-people-tab';
import { IntegrationStatus } from './integration-status';
import { RemoveCommentTokenDialog } from './remove-comment-token-dialog';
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

/** The account, the address and the provider's page of an integration connected with a form. */
function formFacts({ provider, console: settings }: Integration): PageFact[] {
  if (!settings || !isFormProvider(provider)) return [];
  const { account, address, settings_url: url } = settings;
  return [
    ...(account ? [{ label: ACCOUNT_KIND[provider], value: account, mono: true }] : []),
    ...(address ? [{ label: 'Address', value: address, mono: true }] : []),
    ...(url ? [externalFact('Settings', url, PROVIDER_GUIDES[provider].settingsLabel)] : []),
  ];
}

/** Where the integration is managed. */
function originOf(integration: Integration): PageFact[] {
  const { console: settings, repository, provider } = integration;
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
    ...(isFormProvider(provider)
      ? formFacts(integration)
      : [
          externalFact('App', settings.settings_url, 'App settings on GitHub'),
          externalFact('Repositories', settings.installation_url, 'Choose repositories on GitHub'),
          {
            label: 'Comments',
            value: `Posted by ${settings.comment_account ?? 'the app'}`,
          },
        ]),
  ];
}

/** When the integration was last used to see whether it works. */
function checkOf({ check, provider }: Integration): PageFact[] {
  if (!check) return [];
  const { answered, checked_at: at } = check;
  const system = PROVIDER_LABEL[provider];
  let value: PageFact['value'] = `No check got an answer from ${system} yet`;
  if (at)
    value = answered ? (
      <>
        Checked with {system} <TimeAgo at={at} />
      </>
    ) : (
      <>
        The last check got no answer. {system} last answered <TimeAgo at={at} />
      </>
    );
  return [{ label: 'Check', icon: answered ? 'refresh-cw' : 'triangle-alert', value }];
}

/** Whether the provider has tools alone, and its events come another way. */
const withoutEvents = ({ provider }: Integration) =>
  isFormProvider(provider) && PROVIDER_GUIDES[provider].secret === undefined;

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
    ...(withoutEvents(integration)
      ? []
      : [
          factLink(
            'Triggers',
            'zap',
            source ? APP_ROUTES.triggersOnSource(source) : APP_ROUTES.triggers,
            plural(integration.triggers, 'trigger'),
          ),
        ]),
    factLink('Agents', 'bot', APP_ROUTES.agents.list, plural(integration.agents, 'agent')),
    ...checkOf(integration),
    ...originOf(integration),
  ];
}

/** What a feature lacks. The integration works without it, so it is a warning. */
function Warnings({ integration }: { integration: Integration }) {
  const scopes = integration.console?.warnings?.flatMap((warning) => warning.scopes ?? []) ?? [];
  if (scopes.length === 0) return null;
  return (
    <Alert variant="warning">
      <Stack gap="tight" minWidth="none">
        <Text size="supporting" weight="strong">
          The token lacks some permissions
        </Text>
        <Text size="supporting" style={{ overflowWrap: 'anywhere' }}>
          What needs them does not work until you add them in {PROVIDER_LABEL[integration.provider]}{' '}
          and replace the token: {scopes.join(', ')}.
        </Text>
      </Stack>
    </Alert>
  );
}

/** The credentials of a provider with a form, in one menu so that the header stays short. */
function CredentialMenu({
  integration,
  onChoose,
}: {
  integration: Integration;
  onChoose: (kind: CredentialKind) => void;
}) {
  if (!isFormProvider(integration.provider)) return null;
  const { token, secret, clientSignsIn } = PROVIDER_GUIDES[integration.provider];
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button variant="outline" size="sm">
          Replace credential
          <Icon name="chevron-down" size="2xs" />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end">
        <DropdownMenuItem onSelect={() => onChoose('token')}>{token.replace}</DropdownMenuItem>
        {secret && (
          <DropdownMenuItem onSelect={() => onChoose('webhook_secret')}>
            {secret.replace}
          </DropdownMenuItem>
        )}
        {!clientSignsIn && (
          <DropdownMenuItem onSelect={() => onChoose('client')}>
            Replace client id and secret
          </DropdownMenuItem>
        )}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

/** The account that posts GitHub comments: set, replace or remove its token. */
function CommentAccountMenu({
  account,
  onChoose,
}: {
  account: string | undefined;
  onChoose: (change: 'comment_token' | 'remove_comment_token') => void;
}) {
  if (!account) {
    return (
      <Button variant="outline" size="sm" onClick={() => onChoose('comment_token')}>
        Set comment account
      </Button>
    );
  }
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button variant="outline" size="sm">
          Comment account
          <Icon name="chevron-down" size="2xs" />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end">
        <DropdownMenuItem onSelect={() => onChoose('comment_token')}>
          Replace token
        </DropdownMenuItem>
        <DropdownMenuItem onSelect={() => onChoose('remove_comment_token')}>
          Remove token
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

type Change = 'edit' | 'disconnect' | 'remove_comment_token' | CredentialKind;

const isCredential = (change: Change | null): change is CredentialKind =>
  change !== null &&
  change !== 'edit' &&
  change !== 'disconnect' &&
  change !== 'remove_comment_token';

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
              {isFormProvider(integration.provider) ? (
                <CredentialMenu integration={integration} onChoose={setChange} />
              ) : (
                <>
                  <Button variant="outline" size="sm" onClick={() => setChange('private_key')}>
                    Replace private key
                  </Button>
                  <Button variant="outline" size="sm" onClick={() => setChange('webhook_secret')}>
                    Replace webhook secret
                  </Button>
                  <CommentAccountMenu account={settings.comment_account} onChoose={setChange} />
                </>
              )}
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

      <Warnings integration={integration} />

      {isFormProvider(integration.provider) && integration.trigger_source && (
        <FirstEvent integration={integration} />
      )}

      {withoutEvents(integration) && (
        <Text size="supporting" color="muted">
          Events from {PROVIDER_LABEL[integration.provider]} come through a webhook trigger. Create
          one with the {PROVIDER_LABEL[integration.provider]} template under{' '}
          <Anchor asChild size="inherit">
            <Link href={APP_ROUTES.triggers}>Triggers</Link>
          </Anchor>
          .
        </Text>
      )}

      {integration.account_linking.enabled && (
        <IntegrationPeopleTab name={integration.name} provider={integration.provider} />
      )}

      {changeable && change === 'edit' && (
        <EditIntegrationDialog
          name={integration.name}
          provider={integration.provider}
          displayName={integration.display_name}
          settings={settings}
          onClose={close}
          onSaved={saved}
          onStale={stale}
        />
      )}
      {changeable && change === 'remove_comment_token' && (
        <RemoveCommentTokenDialog
          name={integration.name}
          account={settings.comment_account ?? ''}
          version={settings.version}
          onClose={close}
          onSaved={saved}
          onStale={stale}
        />
      )}
      {changeable && isCredential(change) && (
        <ReplaceCredentialDialog
          kind={change}
          name={integration.name}
          provider={integration.provider}
          clientId={settings.client_id}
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
