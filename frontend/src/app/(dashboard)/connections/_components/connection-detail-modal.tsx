/** @tier 3 — connections-scoped. Full grantable-action and usage detail for a
 * connection, reached by clicking its row — the table itself only shows the
 * first few action chips to keep rows from wrapping. */
'use client';

import type { ReactNode } from 'react';
import Link from 'next/link';
import {
  Button,
  Modal,
  ModalBody,
  ModalHeader,
  SectionLabel,
  Separator,
  Stack,
  Text,
} from '@keelgate/hades';
import { adapterProvider, IntegrationMark, ScopeChip } from '@keelgate/components';
import { APP_ROUTES } from '@keelgate/lib/routing';
import { adapterLabel } from '../_types';
import type { ConnectionRow } from '../_types';

// ── DetailSection ───────────────────────────────────────────────────────────

function DetailSection({ label, children }: { label: string; children: ReactNode }) {
  return (
    <Stack gap="snug" minWidth="none">
      <SectionLabel>{label}</SectionLabel>
      {children}
    </Stack>
  );
}

// ── UsedByPill: links to the agent's page, as a button-sized target. ──

function UsedByPill({ slug, name }: { slug: string; name: string }) {
  return (
    <Stack minWidth="none" maxWidth="full">
      <Button asChild variant="outline" size="sm" responsiveSize="lg">
        <Link href={APP_ROUTES.agents.detail(slug)} title={name}>
          <Text as="span" size="caption" truncate>
            {name}
          </Text>
        </Link>
      </Button>
    </Stack>
  );
}

// ── ConnectionDetailModal ────────────────────────────────────────────────────

interface ConnectionDetailModalProps {
  connection: ConnectionRow | null;
  /** The display name of the integration that owns the connection. */
  displayName?: string;
  onClose: () => void;
}

export function ConnectionDetailModal({
  connection,
  displayName,
  onClose,
}: ConnectionDetailModalProps) {
  return (
    <Modal open={!!connection} onClose={onClose} size="lg">
      {connection && (
        <>
          <ModalHeader title={connection.name} description={adapterLabel(connection.adapter)} />
          <Separator />

          <ModalBody constrained>
            <Stack gap="relaxed">
              {connection.integration && (
                <DetailSection label="Integration">
                  <Stack direction="horizontal" align="center">
                    <IntegrationMark
                      integration={connection.integration}
                      provider={adapterProvider(connection.adapter)}
                      displayName={displayName}
                    />
                  </Stack>
                </DetailSection>
              )}

              <DetailSection label={`Grantable actions (${connection.actions.length})`}>
                {connection.actions.length > 0 ? (
                  <Stack direction="horizontal" gap="tight" wrap>
                    {connection.actions.map((action) => (
                      <ScopeChip key={action} scope={action} />
                    ))}
                  </Stack>
                ) : (
                  <Text size="supporting" color="subtle">
                    No grantable actions.
                  </Text>
                )}
              </DetailSection>

              <DetailSection label={`Used by (${connection.usedBy.length})`}>
                {connection.usedBy.length > 0 ? (
                  <Stack direction="horizontal" gap="tight" wrap>
                    {connection.usedBy.map((usage) => (
                      <UsedByPill key={usage.slug} slug={usage.slug} name={usage.name} />
                    ))}
                  </Stack>
                ) : (
                  <Text size="supporting" color="subtle">
                    Not attached to any agents.
                  </Text>
                )}
              </DetailSection>
            </Stack>
          </ModalBody>
        </>
      )}
    </Modal>
  );
}
