/** @tier 3 — connections-scoped. One connection: who uses it, then what it can grant. */
'use client';

import { useState } from 'react';
import Link from 'next/link';
import {
  Button,
  FactList,
  Input,
  Icon,
  Modal,
  ModalBody,
  ModalColumns,
  ModalFooter,
  ModalHeader,
  Stack,
  Text,
  type Fact,
} from '@keelgate/hades';
import {
  adapterProvider,
  AgentAvatar,
  IntegrationMark,
  LocalTime,
  useIsDesktop,
} from '@keelgate/components';
import { isEditableItem, type ConnectionItem } from '@keelgate/shared/console-items';
import { APP_ROUTES } from '@keelgate/lib/routing';
import { adapterLabel } from '../_types';
import type { ConnectionRow } from '../_types';
import { actionCount, groupActions } from './action-groups';

/** From this many actions on, the list has a search field. */
const SEARCH_FROM = 12;

function Group({ title, children }: { title: string; children: React.ReactNode }) {
  return (
    <Stack gap="snug" minWidth="none">
      <Text size="supporting" weight="strong">
        {title}
      </Text>
      {children}
    </Stack>
  );
}

function Actions({ actions }: { actions: readonly string[] }) {
  const [query, setQuery] = useState('');
  if (actions.length === 0) {
    return (
      <Text size="supporting" color="muted">
        This connection declares no actions, so agents cannot be granted anything on it.
      </Text>
    );
  }
  const q = query.trim().toLowerCase();
  const found = groupActions(q ? actions.filter((a) => a.toLowerCase().includes(q)) : actions);
  return (
    <Stack gap="snug">
      {actions.length >= SEARCH_FROM && (
        <Input
          type="search"
          value={query}
          onChange={(e) => setQuery(e.target.value)}
          placeholder="Search actions…"
          aria-label="Search actions"
          startAdornment={<Icon name="search" size="2xs" label="" />}
        />
      )}
      {found.length === 0 ? (
        <Text size="supporting" color="muted">
          No actions match.
        </Text>
      ) : (
        <FactList facts={found.map(({ resource, verbs }) => ({ label: resource, value: verbs }))} />
      )}
    </Stack>
  );
}

interface ConnectionDetailModalProps {
  connection: ConnectionRow | null;
  /** The display name of the integration that owns the connection. */
  displayName?: string;
  /** Why the agents that use it are not known. */
  usedByError?: string | null;
  /** The person may write connections and the tenant takes changes here. */
  canChange?: boolean;
  onChange?: (change: ConnectionChangeKind) => void;
  onClose: () => void;
}

export type ConnectionChangeKind = 'edit' | 'credential' | 'delete';

function facts(item: ConnectionItem): Fact[] {
  return [
    { label: 'Host', value: item.base_host, mono: true },
    {
      label: 'Managed',
      value: item.integration
        ? 'By its integration'
        : item.managed_by === 'file'
          ? 'Managed in files'
          : item.state === 'connecting'
            ? 'In the console, still connecting'
            : 'In the console',
    },
    ...(item.credential_updated_at
      ? [{ label: 'Credential', value: <LocalTime at={item.credential_updated_at} /> }]
      : []),
  ];
}

export function ConnectionDetailModal({
  connection,
  displayName,
  usedByError = null,
  canChange = false,
  onChange,
  onClose,
}: ConnectionDetailModalProps) {
  const isDesktop = useIsDesktop();
  const size = isDesktop ? 'sm' : 'lg';
  if (!connection) return null;
  const item = connection.item;
  const editable = canChange && isEditableItem(item);
  // A short list stays under the rest: it would leave its column empty.
  const columns = connection.actions.length >= SEARCH_FROM;
  const about = (
    <>
      {item && <FactList stacked={!isDesktop} facts={facts(item)} />}

      {connection.integration && (
        <Stack direction="horizontal" align="center">
          <IntegrationMark
            integration={connection.integration}
            provider={adapterProvider(connection.adapter)}
            displayName={displayName}
          />
        </Stack>
      )}

      <Group title="Used by">
        {usedByError ? (
          <Text size="supporting" color="muted">
            Not available. {usedByError}
          </Text>
        ) : connection.usedBy.length === 0 ? (
          <Text size="supporting" color="muted">
            No agent uses this connection.
          </Text>
        ) : (
          <Stack direction="horizontal" gap="tight" wrap>
            {connection.usedBy.map((usage) => (
              <Stack key={usage.slug} minWidth="none" maxWidth="full">
                <Button asChild variant="outline" size="sm" responsiveSize="lg">
                  <Link href={APP_ROUTES.agents.detail(usage.slug)} title={usage.name}>
                    <AgentAvatar slug={usage.slug} size={16} />
                    <Text as="span" size="caption" truncate>
                      {usage.name}
                    </Text>
                  </Link>
                </Button>
              </Stack>
            ))}
          </Stack>
        )}
      </Group>
    </>
  );
  const actions = (
    <Group title={actionCount(connection.actions.length)}>
      <Actions key={connection.name} actions={connection.actions} />
    </Group>
  );
  return (
    <Modal open onClose={onClose} size={columns ? 'wide' : 'xl'}>
      <ModalHeader title={connection.name} description={adapterLabel(connection.adapter)} />
      <ModalBody constrained>
        {columns ? (
          <ModalColumns>
            <Stack gap="spacious">{about}</Stack>
            {actions}
          </ModalColumns>
        ) : (
          <Stack gap="spacious">
            {about}
            {actions}
          </Stack>
        )}
      </ModalBody>
      {editable && (
        <ModalFooter>
          <Stack direction="horizontal" gap="tight" justify="end" wrap grow>
            <Button variant="ghost" size={size} onClick={() => onChange?.('delete')}>
              Delete
            </Button>
            <Button variant="ghost" size={size} onClick={() => onChange?.('credential')}>
              Replace credential
            </Button>
            <Button variant="outline" size={size} onClick={() => onChange?.('edit')}>
              Edit
            </Button>
          </Stack>
        </ModalFooter>
      )}
    </Modal>
  );
}
