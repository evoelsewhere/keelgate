'use client';

/** @tier 3: factories-scoped. Everything the repository brings, what the last sync did with it, and the way into each. A part of
 * the Repository tab. */

import { useState, type ReactNode } from 'react';
import Link from 'next/link';
import {
  Badge,
  Button,
  Card,
  Code,
  ConfirmDialog,
  List,
  ListItem,
  Stack,
  StatusDot,
  Text,
} from '@keelgate/hades';
import { APP_ROUTES } from '@keelgate/lib/routing';
import type { ImportKind, RepositoryImport, RepositoryImportItem } from '@keelgate/shared/api';
import type { FactoryActions } from '../../_hooks/use-factory-actions';
import type { FactoryParts } from '../../_lib/flow-model';
import {
  IMPORT_KINDS,
  itemKey,
  itemName,
  kindCounts,
  sentence,
} from '../../_lib/repository-import';
import { triggerWords } from '../../_lib/trigger-words';

const KIND_TITLE: Record<ImportKind, string> = {
  environments: 'Environments',
  agents: 'Agents',
  triggers: 'Triggers',
};

/** What the last sync did with an item, when that is not "applied". */
const OUTCOME: Record<RepositoryImportItem['outcome'], string> = {
  Projected: 'Applied',
  NameConflict: 'Name taken',
  Invalid: 'Not applied',
  Pending: 'Waits',
  Failed: 'Not applied yet',
};

function describe(item: RepositoryImportItem, parts: FactoryParts) {
  if (item.kind === 'agents') {
    const agent = parts.agents?.find((a) => a.id === item.id);
    if (!agent) return { name: item.name, href: null, detail: null, off: false };
    return {
      name: agent.name,
      href: APP_ROUTES.agents.detail(agent.slug),
      detail: agent.model_id ? agent.model_id.split('/').at(-1)! : null,
      off: false,
    };
  }
  if (item.kind === 'triggers') {
    const trigger = parts.triggers?.find((t) => t.id === item.id);
    if (!trigger) return { name: item.name, href: null, detail: null, off: false };
    const words = triggerWords(trigger);
    const detail: ReactNode = (
      <>
        {words.text}
        {words.value && (
          <>
            {' '}
            <Code>{words.value}</Code>
          </>
        )}
      </>
    );
    return {
      name: item.name,
      href: APP_ROUTES.trigger(trigger.id),
      detail,
      off: !trigger.enabled,
    };
  }
  return { name: item.name, href: APP_ROUTES.environments, detail: null, off: false };
}

function PartRow({ item, parts }: { item: RepositoryImportItem; parts: FactoryParts }) {
  const applied = item.outcome === 'Projected';
  const waits = item.outcome === 'Pending';
  const { name, href, detail, off } = describe(item, parts);
  return (
    <Stack
      direction="horizontal"
      align="center"
      justify="between"
      gap="cozy"
      minWidth="none"
      paddingInline="comfortable"
      paddingBlock="cozy"
    >
      <Stack gap="tight" minWidth="none" grow>
        <Text size="supporting" weight="emphasis" style={{ overflowWrap: 'anywhere' }}>
          {href && item.id ? <Link href={href}>{name}</Link> : name}
        </Text>
        {detail && (
          <Text size="caption" color="muted" style={{ overflowWrap: 'anywhere' }}>
            {detail}
          </Text>
        )}
        {item.message && (
          <Text
            size="caption"
            color={applied || waits ? 'muted' : 'status-error'}
            style={{ overflowWrap: 'anywhere' }}
          >
            {sentence(item.message)}
          </Text>
        )}
      </Stack>
      <Stack direction="horizontal" align="center" gap="snug" shrink>
        {off && (
          <Badge variant="dim" size="sm">
            Off
          </Badge>
        )}
        <Stack direction="horizontal" align="center" gap="tight">
          <StatusDot
            status={applied ? (item.ready ? 'healthy' : 'pending') : waits ? 'pending' : 'error'}
            size="sm"
            aria-hidden
          />
          <Text as="span" size="caption" color="muted">
            {applied && !item.ready && item.kind === 'agents'
              ? 'Being set up'
              : OUTCOME[item.outcome]}
          </Text>
        </Stack>
      </Stack>
    </Stack>
  );
}

export interface PartsListProps {
  factory: RepositoryImport;
  parts: FactoryParts;
  actions: FactoryActions;
  canWrite: boolean;
}

export function PartsList({ factory, parts, actions, canWrite }: PartsListProps) {
  const [replacing, setReplacing] = useState(false);
  const replaceable = factory.items.filter((i) => i.replaceable);
  if (factory.items.length === 0) {
    return (
      <Card>
        <Stack padding="comfortable">
          <Text size="supporting" color="muted">
            Nothing is applied yet.
          </Text>
        </Stack>
      </Card>
    );
  }
  return (
    <Stack gap="comfortable">
      {canWrite && replaceable.length > 0 && (
        <Stack direction="horizontal">
          <Button
            variant="outline"
            size="sm"
            disabled={actions.busy !== null}
            onClick={() => setReplacing(true)}
          >
            {replaceable.length === 1
              ? 'Replace the item that exists already'
              : `Replace the ${replaceable.length} items that exist already`}
          </Button>
        </Stack>
      )}
      {IMPORT_KINDS.map((kind) => {
        const items = factory.items.filter((i) => i.kind === kind);
        if (items.length === 0) return null;
        return (
          <Stack key={kind} gap="snug">
            <Stack direction="horizontal" align="baseline" gap="snug">
              <Text size="supporting" weight="strong">
                {KIND_TITLE[kind]}
              </Text>
              <Text as="span" size="caption" color="subtle" tabular>
                {items.length}
              </Text>
            </Stack>
            <Card>
              <List separator gap="none" aria-label={kindCounts(items)}>
                {items.map((item) => (
                  <ListItem key={itemKey(item)}>
                    <PartRow item={item} parts={parts} />
                  </ListItem>
                ))}
              </List>
            </Card>
          </Stack>
        );
      })}
      <ConfirmDialog
        open={replacing}
        onClose={() => {
          setReplacing(false);
          actions.forget();
        }}
        title="Replace what exists already"
        description={`The settings of ${replaceable.map(itemName).join(', ')} become those of ${factory.repository}, and from then on change there. History and runs stay.`}
        confirmLabel="Replace"
        confirming={actions.busy === 'replace'}
        error={actions.problem?.action === 'replace' ? actions.problem.message : null}
        onConfirm={() =>
          void actions.replace(replaceable.map(itemKey)).then((done) => {
            if (done) setReplacing(false);
          })
        }
      />
    </Stack>
  );
}
