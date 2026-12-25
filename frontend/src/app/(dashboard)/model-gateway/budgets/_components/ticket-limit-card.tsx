/** @tier 3 — budgets-page-scoped. What all runs of one ticket may cost together: its row and its dialog. */
'use client';

import { useState } from 'react';
import {
  Alert,
  Button,
  Card,
  CardContent,
  Input,
  Modal,
  ModalBody,
  ModalFooter,
  ModalHeader,
  Stack,
  Text,
} from '@keelgate/hades';
import { ManagedInGitBadge, PermissionHint } from '@keelgate/components';
import { isDeclared } from '@keelgate/lib/declarative';
import { fmtUsd } from '@keelgate/utils';
import type { TicketLimit } from '../../../policy/_types/api';
import {
  deleteTicketLimitAction,
  putTicketLimitAction,
} from '../../../policy/_actions/ticket-limit';

/** The API refuses more: it would be a typing mistake. */
const MAX_LIMIT = 1_000_000;

export function TicketLimitCard({
  limit,
  unread,
  canWrite,
  onSaved,
}: {
  limit: TicketLimit | null;
  /** The limit could not be read, so nobody knows whether there is one. */
  unread: boolean;
  canWrite: boolean;
  onSaved: () => void;
}) {
  const [editing, setEditing] = useState(false);
  const words = unread
    ? {
        title: 'The ticket limit did not load',
        text: 'Reload the page to see whether there is one.',
      }
    : limit
      ? {
          title: `Ticket limit, ${fmtUsd(limit.limit_usd)}`,
          text: 'Triggers start no new run for an issue or a pull request whose runs cost this much together.',
        }
      : {
          title: 'No ticket limit',
          text: 'Nothing limits what all runs of one issue or pull request cost together.',
        };
  return (
    <Card>
      <CardContent padded>
        <Stack direction="horizontal" align="center" justify="between" gap="cozy" wrap>
          <Stack gap="tight" minWidth="none">
            <Text size="supporting" weight="strong">
              {words.title}
            </Text>
            <Text size="supporting" color="muted">
              {words.text}
            </Text>
          </Stack>
          {isDeclared(limit) ? (
            <ManagedInGitBadge />
          ) : (
            !unread && (
              <PermissionHint allowed={canWrite} action="change the ticket limit">
                <Button variant="outline" disabled={!canWrite} onClick={() => setEditing(true)}>
                  {limit ? 'Edit ticket limit' : 'Set a ticket limit'}
                </Button>
              </PermissionHint>
            )
          )}
        </Stack>
      </CardContent>
      {editing && (
        <TicketLimitModal
          limit={limit}
          onClose={() => setEditing(false)}
          onSaved={() => {
            setEditing(false);
            onSaved();
          }}
        />
      )}
    </Card>
  );
}

function TicketLimitModal({
  limit,
  onClose,
  onSaved,
}: {
  limit: TicketLimit | null;
  onClose: () => void;
  onSaved: () => void;
}) {
  const [value, setValue] = useState(limit ? String(limit.limit_usd) : '');
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const usd = Number(value);
  const valid = value.trim() !== '' && usd > 0 && usd <= MAX_LIMIT;

  const run = async (write: () => Promise<{ ok: true } | { ok: false; message: string }>) => {
    setSaving(true);
    setError(null);
    const result = await write();
    setSaving(false);
    if (result.ok) onSaved();
    else setError(result.message);
  };

  return (
    <Modal open onClose={onClose} size="md">
      <ModalHeader
        title={limit ? 'Edit the ticket limit' : 'Set a ticket limit'}
        description="At the limit triggers start no new run for that ticket. A run at work finishes, and a person may still start one."
      />
      <ModalBody flushY>
        <Stack gap="comfortable">
          <Stack gap="tight">
            <Text size="caption" weight="emphasis">
              Limit for all runs of one ticket, US dollars
            </Text>
            <Input
              type="number"
              placeholder="e.g. 20"
              aria-label="Limit in US dollars"
              value={value}
              onChange={(e) => setValue(e.target.value)}
            />
            <Text size="caption" color="muted">
              A higher limit starts nothing by itself. Deliver again what still matters.
            </Text>
          </Stack>
          {error && <Alert variant="error">{error}</Alert>}
        </Stack>
      </ModalBody>
      <ModalFooter>
        {limit && (
          <Button
            variant="outline"
            size="sm"
            responsiveSize="lg"
            onClick={() => void run(deleteTicketLimitAction)}
            disabled={saving}
          >
            Remove
          </Button>
        )}
        <Button variant="outline" size="sm" responsiveSize="lg" onClick={onClose} disabled={saving}>
          Cancel
        </Button>
        <Button
          size="sm"
          responsiveSize="lg"
          onClick={() => void run(() => putTicketLimitAction(usd))}
          disabled={saving || !valid}
        >
          {saving ? 'Saving…' : 'Save'}
        </Button>
      </ModalFooter>
    </Modal>
  );
}
