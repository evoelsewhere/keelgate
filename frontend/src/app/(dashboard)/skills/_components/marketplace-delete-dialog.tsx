'use client';

/** @tier 3 — skills-scoped. Confirms a delete, naming the bundles that still use the Marketplace. */

import { useState } from 'react';
import { ConfirmDialog, Stack, Text } from '@keelgate/hades';
import type { Marketplace, MarketplaceBundleUse } from '@keelgate/shared/api';
import { deleteMarketplace } from '../_services/skills-api';

interface MarketplaceDeleteDialogProps {
  marketplace: Marketplace;
  onClose: () => void;
  onDeleted: () => void;
}

export function MarketplaceDeleteDialog({
  marketplace,
  onClose,
  onDeleted,
}: MarketplaceDeleteDialogProps) {
  const [bundles, setBundles] = useState<MarketplaceBundleUse[] | null>(null);
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<string | null>(null);

  // The first request is unconfirmed, so the server answers with the bundles when there are any.
  const confirm = async () => {
    setPending(true);
    setError(null);
    const result = await deleteMarketplace(marketplace.slug, bundles !== null);
    setPending(false);
    if (result.ok) onDeleted();
    else if (result.bundles) setBundles(result.bundles);
    else setError(result.message);
  };

  return (
    <ConfirmDialog
      open
      onClose={onClose}
      title={`Delete ${marketplace.slug}?`}
      description={
        bundles
          ? 'These bundles still use skills of this marketplace. Their agents will no longer get those skills.'
          : `The skills of ${marketplace.repository} will no longer be offered.`
      }
      confirmLabel={bundles ? 'Delete anyway' : 'Delete'}
      onConfirm={() => void confirm()}
      confirming={pending}
      error={error}
    >
      {bundles && (
        <Stack gap="tight">
          {bundles.map((b) => (
            <Text key={b.slug} size="caption" weight="emphasis">
              {b.name}
            </Text>
          ))}
        </Stack>
      )}
    </ConfirmDialog>
  );
}
