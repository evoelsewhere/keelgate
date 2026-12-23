'use client';

/** @tier 3 — catalogs/bundles/[bundle]-scoped. One bundle as a two-column detail, its plugins and skills on the
 * left and its agents on the right. Edit opens the bundle wizard. */

import { useMemo, useState } from 'react';
import Link from 'next/link';
import { useRouter } from 'next/navigation';
import {
  Alert,
  Anchor,
  Button,
  Card,
  CardContent,
  CardHeader,
  ConfirmDialog,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
  Icon,
  Stack,
  Tabs,
  TabsContent,
  TabsList,
  TabsTrigger,
  Text,
} from '@keelgate/hades';
import {
  AgentAvatar,
  ManagedInGitNotice,
  PageHeader,
  StatusBadge,
  TimeAgo,
} from '@keelgate/components';
import { plural } from '@keelgate/utils';
import { APP_ROUTES } from '@keelgate/lib/routing';
import type { BundlePlugin, BundleSkill, Marketplace, SkillBundle } from '@keelgate/shared/api';
import { useHasScope } from '../../../../_components/permissions-provider';
import { AGENT_STATE_LABEL, AGENT_STATE_STATUS } from '../../../../agents/_types';
import {
  harnessNotes,
  lossOn,
  pluginKey,
  pluginsOf,
  pluginTitle,
} from '../../../_components/bundle-items';
import { BundlePluginRow } from '../../../_components/bundle-plugin-row';
import { BundleSkillRow } from '../../../_components/bundle-skill-row';
import { HARNESS_LABEL } from '../../../_components/plugin-words';
import { BundleWizard } from '../../../_components/bundle-wizard';
import { useShowMore } from '../../../_hooks/use-show-more';
import {
  BUNDLES_WRITE_SCOPE,
  bundleSkillTitle,
  isDeclared,
  skillKey,
  type BundleAgent,
} from '../../../_types';
import { bundleUsage } from '../../../_services/skills-api';
import type { RunHref } from '../../../_types/usage';
import { BundleUsage } from './bundle-usage';
import { useBundle } from '../_hooks/use-bundle';

interface Props {
  initialBundle: SkillBundle;
  /** Null when the agents could not be read. */
  agents: BundleAgent[] | null;
  marketplaces: Marketplace[];
  runHref?: RunHref;
}

/** Why the last item cannot be removed. */
export const LAST_ITEM = 'A bundle holds at least one skill or plugin. Delete the bundle instead.';

/** Agents named in a confirm before the rest are counted. */
const NAMED_AGENTS = 3;

/** "A, B and 2 more". */
function agentList(agents: BundleAgent[]): string {
  const names = agents.slice(0, NAMED_AGENTS).map((a) => a.name);
  const rest = agents.length - names.length;
  if (rest > 0) names.push(`${rest} more`);
  return new Intl.ListFormat('en-GB', { type: 'conjunction' }).format(names);
}

/** "A stops getting", "A, B and 2 more stop getting". */
export function stopGetting(agents: BundleAgent[]): string {
  return `${agentList(agents)} ${agents.length === 1 ? 'stops' : 'stop'} getting`;
}

/** "its skills and plugins", for what the bundle holds. */
function held(bundle: SkillBundle): string {
  const plugins = pluginsOf(bundle).length > 0;
  if (!plugins) return 'its skills';
  return bundle.skills.length > 0 ? 'its skills and plugins' : 'its plugins';
}

/** "3 agents lose its skills in new runs: A, B and C." */
export function losesItems(agents: BundleAgent[], bundle: SkillBundle): string {
  const verb = agents.length === 1 ? 'loses' : 'lose';
  return `${plural(agents.length, 'agent', 'agents')} ${verb} ${held(bundle)} in new runs: ${agentList(agents)}.`;
}

/** One agent on the bundle: its mark and name, when it last ran and its state. */
function AgentRow({ agent, bundle }: { agent: BundleAgent; bundle: SkillBundle }) {
  const { framework } = agent;
  const losses = framework
    ? harnessNotes([bundle], framework).filter((n) => n.leftOut.length > 0)
    : [];
  const only = pluginsOf(bundle).length === 1;
  return (
    // Inline padding matches the card header's, so the names line up under its title.
    <Stack
      direction="horizontal"
      align="center"
      justify="between"
      gap="cozy"
      paddingInline="relaxed"
      paddingBlock="cozy"
    >
      <AgentAvatar slug={agent.slug} size={28} />
      <Stack gap="tight" grow minWidth="none">
        <Text as="span" size="supporting" truncate>
          <Anchor asChild>
            <Link href={APP_ROUTES.agents.detail(agent.slug)}>{agent.name}</Link>
          </Anchor>
        </Text>
        {agent.framework && (
          <Text as="span" size="caption" color="muted">
            {losses.length === 0 && HARNESS_LABEL[agent.framework]}
            {losses
              .map((n) => lossOn(framework!, n.leftOut, only ? undefined : pluginTitle(n.plugin)))
              .join(' ')}
          </Text>
        )}
        {agent.lastRunAt !== undefined && (
          <Text as="span" size="caption" color="muted">
            {agent.lastRunAt ? (
              <>
                Last run <TimeAgo at={agent.lastRunAt} />
              </>
            ) : (
              'No runs yet'
            )}
          </Text>
        )}
      </Stack>
      <Stack shrink={false} noWrap>
        <StatusBadge
          status={AGENT_STATE_STATUS[agent.state]}
          label={AGENT_STATE_LABEL[agent.state]}
        />
      </Stack>
    </Stack>
  );
}

function AgentsCard({ agents, bundle }: { agents: BundleAgent[] | null; bundle: SkillBundle }) {
  const { shown, more } = useShowMore(agents ?? []);
  const note = (text: string) => (
    <CardContent padded>
      <Text size="supporting" color="muted">
        {text}
      </Text>
    </CardContent>
  );
  return (
    <Card column divide>
      <CardHeader compact title={agents === null ? 'Agents' : `Agents (${agents.length})`} />
      {agents === null
        ? note('The agents could not be loaded.')
        : agents.length === 0
          ? note(
              'No agent uses this bundle yet. Assign it on an agent’s page, under Skills and plugins.',
            )
          : shown.map((a) => <AgentRow key={a.slug} agent={a} bundle={bundle} />)}
      {more && (
        <Stack paddingInline="relaxed" paddingBlock="snug">
          {more}
        </Stack>
      )}
    </Card>
  );
}

export function BundleDetail({ initialBundle, agents, marketplaces, runHref }: Props) {
  const router = useRouter();
  const { bundle, replace, removeSkill, removePlugin, remove, pending, error, clearError } =
    useBundle(initialBundle);
  const loadUsage = useMemo(() => bundleUsage(bundle.slug), [bundle.slug]);
  const editable = useHasScope(BUNDLES_WRITE_SCOPE) && !isDeclared(bundle);
  const [editing, setEditing] = useState(false);
  const [deleting, setDeleting] = useState(false);
  const [removing, setRemoving] = useState<{ title: string; run: () => Promise<boolean> } | null>(
    null,
  );
  // A removal changes no run while no agent has the bundle, so it needs no confirm.
  const ask = (title: string, run: () => Promise<boolean>) =>
    agents?.length === 0 ? void run() : setRemoving({ title, run });
  const askRemove = (s: BundleSkill) => ask(bundleSkillTitle(s), () => removeSkill(s));
  const askRemovePlugin = (p: BundlePlugin) => ask(pluginTitle(p), () => removePlugin(p));
  const plugins = pluginsOf(bundle);
  const last = plugins.length + bundle.skills.length === 1;
  const close = () => {
    setRemoving(null);
    setDeleting(false);
    clearError();
  };

  const overview = (
    // The agents card sits beside the skills from xl and under them below, where 372px for it
    // would leave the skills a sliver.
    <Stack direction={{ base: 'vertical', xl: 'horizontal' }} gap="relaxed">
      <Stack grow minWidth="none" gap="relaxed">
        {plugins.length > 0 && (
          <Card column divide>
            <CardHeader
              compact
              title={`Plugins (${plugins.length})`}
              description="Each comes whole and follows its accepted updates."
            />
            {plugins.map((p) => (
              <BundlePluginRow
                key={pluginKey(p)}
                plugin={p}
                {...(editable && !pending && { onRemove: askRemovePlugin })}
                {...(last && { removeBlocked: LAST_ITEM })}
              />
            ))}
          </Card>
        )}
        {bundle.skills.length > 0 && (
          <Card column divide>
            <CardHeader compact title={`Skills (${bundle.skills.length})`} />
            {bundle.skills.map((s, i) => (
              <BundleSkillRow
                key={skillKey(s)}
                skill={s}
                order={i + 1}
                {...(editable && !pending && { onRemove: askRemove })}
                {...(last && { removeBlocked: LAST_ITEM })}
              />
            ))}
          </Card>
        )}
      </Stack>
      <Stack
        minWidth={{ base: 'none', xl: 'detail-panel' }}
        maxWidth={{ base: 'full', xl: 'detail-panel' }}
      >
        <AgentsCard agents={agents} bundle={bundle} />
      </Stack>
    </Stack>
  );

  return (
    <Stack gap="relaxed">
      <PageHeader
        title={bundle.name}
        {...(bundle.description && { description: bundle.description })}
        actions={
          editable ? (
            <>
              <Button variant="outline" size="sm" onClick={() => setEditing(true)}>
                <Icon name="edit" size="xs" label="" />
                Edit
              </Button>
              <DropdownMenu>
                <DropdownMenuTrigger asChild>
                  <Button
                    variant="ghost"
                    size="icon-sm"
                    aria-label={`More actions for ${bundle.name}`}
                  >
                    <Icon name="more-horizontal" size="2xs" label="" />
                  </Button>
                </DropdownMenuTrigger>
                <DropdownMenuContent align="end">
                  <DropdownMenuItem onSelect={() => setDeleting(true)}>Delete</DropdownMenuItem>
                </DropdownMenuContent>
              </DropdownMenu>
            </>
          ) : undefined
        }
      />
      {isDeclared(bundle) && <ManagedInGitNotice declared repository={bundle.repository} />}
      {bundle.fromPlugin && (
        <Text size="supporting" color="muted">
          Made from the plugin {bundle.fromPlugin.plugin} of{' '}
          <Anchor asChild>
            <Link href={APP_ROUTES.catalogs.source(bundle.fromPlugin.source)}>
              {bundle.fromPlugin.source}
            </Link>
          </Anchor>
          .{' '}
          {bundle.fromPlugin.edited
            ? 'It was edited here, so updates of the source leave it as it is.'
            : 'Updates of the source change its skills until someone edits it.'}
        </Text>
      )}
      {error && !removing && !deleting && (
        <Alert variant="error">
          <Text size="caption" color="status-error">
            {error}
          </Text>
        </Alert>
      )}
      <Tabs defaultValue="overview">
        <TabsList>
          <TabsTrigger value="overview">Overview</TabsTrigger>
          <TabsTrigger value="usage">Usage</TabsTrigger>
        </TabsList>
        <TabsContent value="overview">{overview}</TabsContent>
        <TabsContent value="usage">
          <BundleUsage key={bundle.slug} load={loadUsage} runHref={runHref} />
        </TabsContent>
      </Tabs>
      <ConfirmDialog
        open={!!removing}
        onClose={close}
        onConfirm={() => {
          if (removing) void removing.run().then((ok) => ok && setRemoving(null));
        }}
        confirming={pending}
        error={error}
        title={`Remove ${removing?.title ?? ''}?`}
        description={
          agents
            ? `${stopGetting(agents)} it in new runs.`
            : 'Its agents stop getting it in new runs.'
        }
        confirmLabel="Remove"
      />
      <ConfirmDialog
        open={deleting}
        onClose={close}
        onConfirm={() => void remove().then((ok) => ok && router.push(APP_ROUTES.catalogs.bundles))}
        confirming={pending}
        error={error}
        title={`Delete ${bundle.name}?`}
        description={
          agents === null
            ? `Its agents stop getting ${held(bundle)} in new runs.`
            : agents.length
              ? losesItems(agents, bundle)
              : 'No agent uses it.'
        }
        confirmLabel="Delete"
      />
      {editing && (
        <BundleWizard
          marketplaces={marketplaces}
          editing={bundle}
          onClose={() => setEditing(false)}
          onSaved={(saved) => {
            replace(saved);
            setEditing(false);
          }}
        />
      )}
    </Stack>
  );
}
