'use client';

/**
 * @tier 3: factories-scoped. One factory: its state and what can be done with it, and the tabs Flow, Tickets, Agents,
 * Triggers, Deliveries, People, Limits and Repository. The address holds the tab, the chosen step and the followed ticket.
 */

import { useMemo, useState, type ReactNode } from 'react';
import Link from 'next/link';
import { usePathname, useRouter, useSearchParams } from 'next/navigation';
import {
  Alert,
  Button,
  Card,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
  EmptyState,
  Icon,
  Skeleton,
  Stack,
  Tabs,
  TabsContent,
  TabsList,
  TabsTrigger,
  Text,
} from '@keelgate/hades';
import { PageHeader, TimeAgo } from '@keelgate/components';
import { NewTabLink } from '@keelgate/components/links';
import { APP_ROUTES } from '@keelgate/lib/routing';
import type { FactoryRight } from '@keelgate/shared/api';
import { fmtUsd, plural } from '@keelgate/utils';
import { useHasScope, useTenantLocked } from '../../../_components/permissions-provider';
import { useFactory } from '../../_hooks/use-factory';
import { useFactoryActions } from '../../_hooks/use-factory-actions';
import { useMayGiveRoles } from '../../_hooks/use-may-give-roles';
import { flowModel } from '../../_lib/flow-model';
import {
  factoryState,
  factoryTriggers,
  inWork,
  isOff,
  mayIn,
  mayWriteAgents,
  orMore,
} from '../../_lib/factory-words';
import { errorLines, refusedItems } from '../../_lib/repository-import';
import { openBuilder } from '../../../agents/_lib/builder-url';
import { DeleteFactoryDialog } from '../delete-factory-dialog';
import { FactoryDialog } from '../factory-dialog';
import { FactoryState } from '../factory-state';
import { AgentsTab } from './agents-tab';
import { DeliveriesTab } from './deliveries-tab';
import { ExportTab } from './export-tab';
import { FlowTab, TicketsMissing } from './flow-tab';
import { LimitsTab } from './limits-tab';
import { PeopleTab } from './people-tab';
import { PowerDialog } from './power-dialog';
import { RepositoryTab } from './repository-tab';
import { TicketList } from './ticket-list';
import { TriggersTab } from './triggers-tab';

const TABS = [
  'flow',
  'tickets',
  'agents',
  'triggers',
  'deliveries',
  'people',
  'limits',
  'repository',
] as const;
type Tab = (typeof TABS)[number];

/** The tab an address names. What the repository brings was once a tab of its own, `parts`. */
const tabOf = (named: string | null): Tab =>
  named === 'parts' ? 'repository' : (TABS.find((tab) => tab === named) ?? 'flow');

function Loading() {
  return (
    <Stack gap="comfortable" role="status" aria-label="Loading the factory" aria-busy="true">
      <Stack gap="snug">
        <Skeleton shape="line" width="quarter" size="lg" />
        <Skeleton shape="line" width="half" size="xs" />
      </Stack>
      <Card>
        <Stack padding="comfortable">
          <Skeleton shape="block" width="full" size="lg" />
        </Stack>
      </Card>
    </Stack>
  );
}

function Count({ children }: { children: ReactNode }) {
  return (
    <Text
      as="span"
      size="supporting"
      color="subtle"
      tabular
      style={{ marginLeft: 6, lineHeight: 'inherit' }}
    >
      {children}
    </Text>
  );
}

export function FactoryPage({ id }: { id: string }) {
  const router = useRouter();
  const pathname = usePathname();
  const search = useSearchParams()?.toString() ?? '';
  const {
    factory: read,
    activity,
    agents,
    triggers,
    providers,
    partsAnswered,
    refreshMembers,
    refreshTriggers,
  } = useFactory(id);
  const factory = read.data;
  const repository = factory?.import;
  const actions = useFactoryActions(id, (next) => {
    // The members follow with the next read.
    if (factory) read.replace({ ...factory, import: next });
    read.refresh();
    activity.refresh();
  });
  const locked = useTenantLocked();
  const may = (right: FactoryRight) => !locked && !!factory && mayIn(factory, right);
  const canManage = may('manage');
  const givesHere = useMayGiveRoles(id);
  const readsGrants = useHasScope('platform:grants:read');
  const [power, setPower] = useState<'on' | 'off' | null>(null);
  const [dialog, setDialog] = useState<'edit' | 'delete' | null>(null);

  const params = useMemo(() => new URLSearchParams(search), [search]);
  const named = tabOf(params.get('tab'));
  // General has no people of its own: whoever may see every agent sees it.
  const people = !!factory && !factory.general && (readsGrants || givesHere);
  // Who manages a factory of the console can put it into a repository there.
  const canExport = !!factory && !factory.general && !repository && canManage;
  const missing =
    (named === 'repository' && factory && !repository && !canExport) ||
    (named === 'people' && !people) ||
    (named === 'limits' && !!factory?.general);
  const tab = missing ? 'flow' : named;

  // The history API changes only the query, which Next passes on to useSearchParams without asking the server. Another tab
  // is a place to come back from; a step or a ticket is not.
  const go = (changes: Record<string, string | null>, entry = false) => {
    const next = new URLSearchParams(window.location.search);
    for (const [key, value] of Object.entries(changes)) {
      if (value === null) next.delete(key);
      else next.set(key, value);
    }
    const query = next.toString();
    window.history[entry ? 'pushState' : 'replaceState'](
      null,
      '',
      query ? `${pathname}?${query}` : pathname,
    );
  };
  // A step chosen on one tab is not chosen on the next.
  const setTab = (next: string) => go({ tab: next === 'flow' ? null : next, step: null }, true);

  const parts = useMemo(() => ({ agents, triggers, providers }), [agents, triggers, providers]);
  const model = useMemo(
    () => factory && flowModel(factory, parts, activity.data),
    [factory, parts, activity.data],
  );

  if (factory && !partsAnswered) return <Loading />;
  if (!factory || !model) {
    if (read.error === null) return <Loading />;
    const gone = read.status === 404;
    return (
      <Stack role="alert">
        <EmptyState
          page
          icon={gone ? 'search-x' : 'triangle-alert'}
          title={gone ? 'Factory not found' : 'The factory did not load'}
          description={gone ? 'It may have been deleted.' : read.error}
          action={
            <Stack direction="horizontal" gap="snug" wrap justify="center">
              {!gone && <Button onClick={read.refresh}>Try again</Button>}
              <Button variant="outline" asChild>
                <Link href={APP_ROUTES.factories.list}>Back to factories</Link>
              </Button>
            </Stack>
          }
        />
      </Stack>
    );
  }

  const mine = factoryTriggers(factory, triggers);
  const running = mine.filter((t) => t.enabled);
  const refused = repository ? refusedItems(repository) : [];
  const tickets = activity.data?.tickets ?? [];
  const working = activity.data ? inWork(activity.data) : null;

  // What comes from a repository is added there.
  const newAgent =
    !locked && !repository && mayWriteAgents(factory) ? (
      <Button variant="outline" size="sm" onClick={() => openBuilder('new', factory.id)}>
        <Icon name="plus" size="xs" />
        New agent
      </Button>
    ) : undefined;

  const synced = repository?.checked_at ? (
    <>
      {repository.error ? 'checked' : 'synced'} <TimeAgo at={repository.checked_at} />
    </>
  ) : (
    'not synced yet'
  );

  return (
    <Stack gap="comfortable">
      <PageHeader
        title={factory.name}
        status={<FactoryState {...factoryState(factory, mine)} />}
        {...(factory.description && { description: factory.description })}
        facts={[
          ...(repository
            ? [
                {
                  label: 'Repository',
                  value: (
                    <NewTabLink href={`https://github.com/${repository.repository}`}>
                      {repository.repository}
                      {repository.branch && `@${repository.branch}`}
                    </NewTabLink>
                  ),
                  mono: true,
                },
                { label: 'Last sync', value: actions.busy === 'sync' ? 'syncing…' : synced },
              ]
            : []),
          ...(activity.data
            ? [
                {
                  label: 'Tickets in work',
                  value: `${plural(working!, 'ticket', 'tickets')} in work`,
                },
                {
                  label: 'Spend',
                  value: `${activity.data.capped ? 'over ' : ''}${fmtUsd(activity.data.cost_usd)} in 7 days`,
                },
              ]
            : []),
        ]}
        actions={
          <>
            {canManage && repository && (
              <Button
                variant="outline"
                disabled={actions.busy !== null}
                onClick={() => void actions.sync()}
              >
                {actions.busy === 'sync' ? 'Syncing…' : 'Sync now'}
              </Button>
            )}
            {(may('triggers:switch') || may('triggers:write')) && mine.length > 0 && (
              <Button variant="outline" onClick={() => setPower(isOff(mine) ? 'on' : 'off')}>
                {isOff(mine) ? 'Turn on' : 'Pause'}
              </Button>
            )}
            {canManage && !repository && !factory.general && (
              <DropdownMenu>
                <DropdownMenuTrigger asChild>
                  <Button
                    variant="ghost"
                    size="icon"
                    aria-label={`More actions for ${factory.name}`}
                  >
                    <Icon name="more-horizontal" size="xs" label="" />
                  </Button>
                </DropdownMenuTrigger>
                <DropdownMenuContent align="end">
                  <DropdownMenuItem onSelect={() => setDialog('edit')}>Edit</DropdownMenuItem>
                  <DropdownMenuItem onSelect={() => setDialog('delete')}>Delete</DropdownMenuItem>
                </DropdownMenuContent>
              </DropdownMenu>
            )}
          </>
        }
      />

      {actions.problem?.action === 'sync' && (
        <Alert variant="error">{actions.problem.message}</Alert>
      )}
      {repository?.error && (
        <Alert variant="error">
          <Stack gap="tight">
            {errorLines(repository.error).map((line) => (
              <Text key={line} size="supporting" style={{ overflowWrap: 'anywhere' }}>
                {line}
              </Text>
            ))}
            <Text size="caption" color="muted">
              Everything it brought before stays as it is.
            </Text>
          </Stack>
        </Alert>
      )}
      {refused.length > 0 && tab !== 'repository' && (
        <Alert variant="warning">
          <Stack direction="horizontal" align="center" gap="snug" wrap>
            <Text size="supporting">
              {`${plural(refused.length, 'part was', 'parts were')} not applied.`}
            </Text>
            <Button variant="outline" size="xs" onClick={() => setTab('repository')}>
              See why
            </Button>
          </Stack>
        </Alert>
      )}
      {activity.error && activity.data && (
        <Text size="caption" color="muted" role="alert">
          The tickets and figures may be out of date. {activity.error}
        </Text>
      )}

      <Tabs value={tab} onValueChange={setTab}>
        <TabsList>
          <TabsTrigger value="flow">Flow</TabsTrigger>
          <TabsTrigger value="tickets">
            Tickets
            {activity.data && <Count>{orMore(tickets.length, activity.data.tickets_capped)}</Count>}
          </TabsTrigger>
          <TabsTrigger value="agents">
            Agents
            <Count>{factory.agents.length}</Count>
          </TabsTrigger>
          <TabsTrigger value="triggers">
            Triggers
            <Count>{factory.triggers.length}</Count>
          </TabsTrigger>
          <TabsTrigger value="deliveries">Deliveries</TabsTrigger>
          {people && <TabsTrigger value="people">People</TabsTrigger>}
          {!factory.general && <TabsTrigger value="limits">Limits</TabsTrigger>}
          {(repository || canExport) && (
            <TabsTrigger value="repository">
              Repository
              {!!factory.proposals?.length && <Count>{factory.proposals.length}</Count>}
            </TabsTrigger>
          )}
        </TabsList>
        <TabsContent value="flow">
          {model.nodes.length === 0 ? (
            <EmptyState
              icon="place-factories"
              title="Nobody works here yet"
              description="The diagram shows the agents of the factory, what starts them and how they hand work over."
              action={newAgent}
            />
          ) : (
            <FlowTab
              model={model}
              inRepository={repository !== undefined}
              activity={activity.data}
              activityError={activity.error}
              selected={params.get('step')}
              onSelect={(step) => go({ step })}
              followed={params.get('ticket')}
              onFollow={(ticket) => go({ ticket })}
              onAllTickets={() => setTab('tickets')}
              actions={{
                agents,
                onSwitched: refreshTriggers,
                onDeliveries: (step) => go({ tab: 'deliveries', step }, true),
              }}
            />
          )}
        </TabsContent>
        <TabsContent value="tickets">
          {tickets.length > 0 ? (
            <Stack gap="snug">
              <TicketList
                model={model}
                tickets={tickets}
                onFollow={(ticket) => go({ tab: null, ticket }, true)}
              />
              <Text size="caption" color="subtle">
                {activity.data!.tickets_capped
                  ? `The first ${tickets.length} tickets with a run in the last 30 days: those that wait for a reply, those at work, then the newest.`
                  : 'Tickets with a run in the last 30 days.'}{' '}
                Whether a pull request was merged is not known here.
              </Text>
            </Stack>
          ) : (
            <TicketsMissing activity={activity.data} error={activity.error} />
          )}
        </TabsContent>
        <TabsContent value="agents">
          <AgentsTab factory={factory} parts={parts} newAgent={newAgent} onMoved={refreshMembers} />
        </TabsContent>
        <TabsContent value="triggers">
          <TriggersTab factory={factory} parts={parts} onChanged={refreshMembers} />
        </TabsContent>
        <TabsContent value="deliveries">
          <DeliveriesTab
            factory={factory}
            parts={parts}
            model={model}
            step={params.get('step')}
            onStep={(step) => go({ step })}
            onChanged={refreshTriggers}
          />
        </TabsContent>
        {people && (
          <TabsContent value="people">
            <PeopleTab factory={factory} />
          </TabsContent>
        )}
        {!factory.general && (
          <TabsContent value="limits">
            <LimitsTab factory={factory} onSaved={read.refresh} />
          </TabsContent>
        )}
        {canExport && (
          <TabsContent value="repository">
            <ExportTab factory={factory} onChanged={read.refresh} />
          </TabsContent>
        )}
        {repository && (
          <TabsContent value="repository">
            <RepositoryTab
              factory={repository}
              parts={parts}
              actions={actions}
              proposals={factory.proposals ?? []}
              canWrite={canManage}
              onDisconnected={() => {
                // The factory stays, and has no repository to show.
                setTab('flow');
                read.refresh();
              }}
            />
          </TabsContent>
        )}
      </Tabs>

      {dialog === 'edit' && (
        <FactoryDialog
          factory={factory}
          onClose={() => setDialog(null)}
          onSaved={(saved) => {
            setDialog(null);
            // The answer to a write does not say what the person may do there.
            read.replace({ ...saved, ...(factory.rights && { rights: factory.rights }) });
            read.refresh();
          }}
        />
      )}
      {dialog === 'delete' && (
        <DeleteFactoryDialog
          factory={factory}
          onClose={() => setDialog(null)}
          onDeleted={() => router.push(APP_ROUTES.factories.list)}
        />
      )}
      {power && (
        <PowerDialog
          name={factory.name}
          to={power}
          triggers={power === 'off' ? running : mine}
          newStartOn={!!repository && !repository.start_disabled && repository.follow}
          onClose={() => setPower(null)}
          onChanged={refreshTriggers}
        />
      )}
    </Stack>
  );
}
