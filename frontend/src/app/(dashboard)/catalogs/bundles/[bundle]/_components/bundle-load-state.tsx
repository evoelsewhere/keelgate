'use client';

/**
 * @tier 3 — skills/bundles/[bundle]-scoped. The bundle page where there is no bundle to show: none at
 * this address, or a read that failed.
 */

import Link from 'next/link';
import { Button, EmptyState } from '@keelgate/hades';
import { APP_ROUTES } from '@keelgate/lib/routing';
import { LoadErrorAlert } from '../../../_components/load-error-alert';

export function BundleLoadState({ status, message }: { status: number; message: string }) {
  if (status !== 404) return <LoadErrorAlert error={{ status, message }} />;
  return (
    <EmptyState
      page
      icon="library"
      title="Bundle not found"
      description="No bundle matches this address."
      action={
        <Button asChild variant="outline">
          <Link href={APP_ROUTES.catalogs.bundles}>Back to bundles</Link>
        </Button>
      }
    />
  );
}
