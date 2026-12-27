'use client';

/**
 * @tier 3 — catalogs/sources-scoped. Removing a source, an uploaded skill or an uploaded plugin.
 * While bundles hold any of it, the dialog names them and their agents instead.
 */

import { useEffect, useState } from 'react';
import Link from 'next/link';
import {
  Anchor,
  Button,
  ConfirmDialog,
  Modal,
  ModalBody,
  ModalFooter,
  ModalHeader,
  Stack,
  Text,
} from '@keelgate/hades';
import { APP_ROUTES } from '@keelgate/lib/routing';
import type { SkillSourceBundle } from '@keelgate/shared/api';
import { fetchBundles } from '../../../_services/skills-api';
import type { BundleRow, SkillsLoadError } from '../../../_types';

interface Props {
  /** What is removed, by the name a person knows. */
  name: string;
  /** The bundles that hold a skill or a plugin of it. */
  holders: SkillSourceBundle[];
  /** What goes with it, for a person who did not think of it: "The plugin it belongs to goes with it." */
  note?: string;
  remove: () => Promise<{ error: SkillsLoadError | null }>;
  onRemoved: () => void;
  onClose: () => void;
}

export function RemoveDialog({ name, holders, note, remove, onRemoved, onClose }: Props) {
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [bundles, setBundles] = useState<BundleRow[]>([]);
  const held = holders.length > 0;

  // The agents of the bundles, so that the person sees who gets the skills.
  useEffect(() => {
    let mounted = true;
    if (!held) return;
    void fetchBundles().then((res) => {
      if (mounted && !res.error) setBundles(res.data);
    });
    return () => {
      mounted = false;
    };
  }, [held]);

  async function confirm() {
    setPending(true);
    const res = await remove();
    if (res.error) {
      setPending(false);
      setError(res.error.message);
      return;
    }
    onRemoved();
  }

  if (!held) {
    return (
      <ConfirmDialog
        open
        onClose={pending ? () => undefined : onClose}
        onConfirm={() => void confirm()}
        confirming={pending}
        error={error}
        title={`Remove ${name}?`}
        description={`No bundle holds it. ${note ? `${note} ` : ''}Runs in progress keep what they started with.`}
        confirmLabel="Remove"
      />
    );
  }
  return (
    <Modal open onClose={onClose}>
      <ModalHeader title={`${name} is in use`} description="Take it out of these bundles first." />
      <ModalBody>
        <Stack gap="cozy">
          {note && <Text size="supporting">{note}</Text>}
          {holders.map((holder) => {
            const agents = bundles.find((b) => b.slug === holder.slug)?.agents;
            return (
              <Stack key={holder.slug} gap="tight">
                <Text size="supporting">
                  <Anchor asChild>
                    <Link href={APP_ROUTES.catalogs.bundle(holder.slug)}>{holder.name}</Link>
                  </Anchor>
                </Text>
                {!!holder.plugins?.length && (
                  <Text size="caption" color="muted">
                    Holds the {holder.plugins.length === 1 ? 'plugin' : 'plugins'}{' '}
                    {holder.plugins.join(', ')}
                  </Text>
                )}
                {agents && (
                  <Text size="caption" color="muted">
                    {agents.length
                      ? `Used by ${agents.map((a) => a.name).join(', ')}`
                      : 'Used by no agent'}
                  </Text>
                )}
              </Stack>
            );
          })}
        </Stack>
      </ModalBody>
      <ModalFooter>
        <Button variant="ghost" size="sm" onClick={onClose}>
          Close
        </Button>
      </ModalFooter>
    </Modal>
  );
}
