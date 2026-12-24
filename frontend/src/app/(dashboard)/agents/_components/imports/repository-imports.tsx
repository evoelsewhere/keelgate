'use client';

/**
 * @tier 3 — agents-scoped. The repositories the tenant imports from: a header button, and the list
 * it opens with the state of each, its sync and a way to disconnect it.
 */

import { useState } from 'react';
import {
  Alert,
  Anchor,
  Badge,
  Button,
  Card,
  CardContent,
  ConfirmDialog,
  Icon,
  List,
  ListItem,
  SectionLabel,
  Stack,
  StatusDot,
  Text,
  Toggle,
} from '@keelgate/hades';
import { TimeAgo } from '@keelgate/components';
import type { RepositoryImport } from '@keelgate/shared/api';
import type { WriteResult } from '@keelgate/lib/write-request';
import {
  importState,
  itemKey,
  itemName,
  kindCounts,
  notedItems,
  refusedItems,
  shortCommit,
  type ImportState,
} from '../../_lib/repository-import';
import {
  applyImport,
  disconnectImport,
  followImport,
} from '../../_services/repository-imports-api';

export interface RepositoriesButtonProps {
  imports: RepositoryImport[];
  open: boolean;
  onToggle: () => void;
}

/** Opens the list. */
export function RepositoriesButton({ imports, open, onToggle }: RepositoriesButtonProps) {
  const trouble = imports.some((i) => ['error', 'refused'].includes(importState(i)));
  return (
    <Button variant="ghost" aria-expanded={open} onClick={onToggle}>
      <Icon name="git-branch" size="xs" />
      Repositories
      <Badge variant={trouble ? 'degraded' : 'secondary'} size="sm">
        {imports.length}
      </Badge>
    </Button>
  );
}

export interface RepositoryImportsProps {
  imports: RepositoryImport[];
  /** The person may write agents and the tenant takes writes from the console. */
  canWrite: boolean;
  onAdd: () => void;
  onChange: (next: RepositoryImport) => void;
  /** The items changed, or an import is gone. */
  onRefresh: () => void;
}

export function RepositoryImports({
  imports,
  canWrite,
  onAdd,
  onChange,
  onRefresh,
}: RepositoryImportsProps) {
  return (
    <Stack gap="cozy">
      <Stack direction="horizontal" align="center" justify="between" gap="snug">
        <SectionLabel>Repositories</SectionLabel>
        {canWrite && (
          <Button variant="ghost" size="sm" onClick={onAdd}>
            <Icon name="plus" size="xs" />
            Import another
          </Button>
        )}
      </Stack>
      <Stack gap="snug">
        {imports.map((imp) => (
          <ImportCard
            key={imp.id}
            imp={imp}
            canWrite={canWrite}
            onChange={onChange}
            onRefresh={onRefresh}
          />
        ))}
      </Stack>
    </Stack>
  );
}

const DOT: Record<ImportState, 'error' | 'degraded' | 'pending' | 'healthy'> = {
  error: 'error',
  refused: 'degraded',
  working: 'pending',
  synced: 'healthy',
};

function stateWords(imp: RepositoryImport): string {
  const refused = refusedItems(imp).length;
  return {
    error: 'Not synced',
    refused: `${refused} of ${imp.items.length} items not applied`,
    working: 'Applying the changes',
    synced: kindCounts(imp.items),
  }[importState(imp)];
}

function ImportCard({
  imp,
  canWrite,
  onChange,
  onRefresh,
}: Omit<RepositoryImportsProps, 'imports' | 'onAdd'> & { imp: RepositoryImport }) {
  const [busy, setBusy] = useState<'sync' | 'follow' | 'disconnect' | null>(null);
  const [problem, setProblem] = useState<string | null>(null);
  const [leaving, setLeaving] = useState(false);
  const [replacing, setReplacing] = useState(false);
  const noted = notedItems(imp);
  const replaceable = imp.items.filter((i) => i.replaceable);

  async function change(what: 'sync' | 'follow', send: Promise<WriteResult<RepositoryImport>>) {
    setBusy(what);
    setProblem(null);
    const res = await send;
    setBusy(null);
    if (!res.ok) return setProblem(res.message);
    setReplacing(false);
    onChange(res.data);
    onRefresh();
  }

  async function disconnect() {
    setBusy('disconnect');
    setProblem(null);
    const res = await disconnectImport(imp.id);
    setBusy(null);
    if (!res.ok) return setProblem(res.message);
    setLeaving(false);
    onRefresh();
  }

  return (
    <Card subtle>
      <CardContent padded compact>
        <Stack gap="cozy">
          <Stack direction={{ base: 'vertical', md: 'horizontal' }} justify="between" gap="cozy">
            <Stack gap="tight" minWidth="none">
              <Stack direction="horizontal" align="center" gap="snug" wrap>
                <Text as="span" size="supporting" weight="heavy">
                  {imp.name}
                </Text>
                <Anchor
                  href={`https://github.com/${imp.repository}`}
                  target="_blank"
                  rel="noopener noreferrer"
                >
                  <Text as="span" size="caption" mono>
                    {imp.repository}
                    {imp.branch && `@${imp.branch}`}
                  </Text>
                </Anchor>
              </Stack>
              <Stack direction="horizontal" align="center" gap="snug" role="status">
                <StatusDot status={DOT[importState(imp)]} />
                <Text as="span" size="caption">
                  {busy === 'sync' ? 'Syncing…' : stateWords(imp)}
                </Text>
              </Stack>
              <Text size="micro" color="subtle">
                {imp.commit && `commit ${shortCommit(imp.commit)}, `}
                {imp.checked_at && (
                  <>
                    checked <TimeAgo at={imp.checked_at} />,{' '}
                  </>
                )}
                with the rights of {imp.approved_by.name || imp.approved_by.id}
              </Text>
            </Stack>
            {canWrite && (
              <Stack direction="horizontal" align="center" gap="snug" wrap>
                <Stack direction="horizontal" align="center" gap="snug">
                  <Text as="span" size="caption" color="muted">
                    Auto sync
                  </Text>
                  <Toggle
                    checked={imp.follow}
                    disabled={busy !== null}
                    aria-label={`Sync ${imp.repository} automatically`}
                    onChange={(follow) => void change('follow', followImport(imp.id, follow))}
                  />
                </Stack>
                <Button
                  variant="secondary"
                  size="sm"
                  disabled={busy !== null}
                  onClick={() => void change('sync', applyImport(imp.id))}
                >
                  Sync now
                </Button>
                <Button
                  variant="ghost"
                  size="sm"
                  disabled={busy !== null}
                  onClick={() => setLeaving(true)}
                >
                  Disconnect
                </Button>
              </Stack>
            )}
          </Stack>

          {imp.error && (
            <Alert variant="error">{imp.error} Everything it brought before stays as it is.</Alert>
          )}
          {noted.length > 0 && (
            <List gap="tight">
              {noted.map((item) => (
                <ListItem key={`${item.kind}/${item.name}`}>
                  <Text size="caption">
                    <Text as="span" size="caption" weight="strong">
                      {itemName(item)}
                    </Text>
                    {item.message && `: ${item.message}`}
                  </Text>
                </ListItem>
              ))}
            </List>
          )}
          {canWrite && replaceable.length > 0 && (
            <Stack direction="horizontal">
              <Button
                variant="outline"
                size="sm"
                disabled={busy !== null}
                onClick={() => setReplacing(true)}
              >
                {replaceable.length === 1
                  ? 'Replace the item that exists already'
                  : `Replace the ${replaceable.length} items that exist already`}
              </Button>
            </Stack>
          )}
          {problem && !leaving && !replacing && <Alert variant="error">{problem}</Alert>}
        </Stack>
      </CardContent>
      <ConfirmDialog
        open={leaving}
        onClose={() => {
          setLeaving(false);
          setProblem(null);
        }}
        title="Disconnect the repository"
        description={`${kindCounts(imp.items) || 'Nothing'} from ${imp.repository} will stay and work as before. They no longer change with the repository, and you can edit them here.`}
        confirmLabel="Disconnect"
        confirming={busy === 'disconnect'}
        error={problem}
        onConfirm={() => void disconnect()}
      />
      <ConfirmDialog
        open={replacing}
        onClose={() => {
          setReplacing(false);
          setProblem(null);
        }}
        title="Replace what exists already"
        description={`The settings of ${replaceable.map(itemName).join(', ')} become those of ${imp.repository}, and from then on change there. History and runs stay.`}
        confirmLabel="Replace"
        confirming={busy === 'sync'}
        error={problem}
        onConfirm={() => void change('sync', applyImport(imp.id, replaceable.map(itemKey)))}
      />
    </Card>
  );
}
