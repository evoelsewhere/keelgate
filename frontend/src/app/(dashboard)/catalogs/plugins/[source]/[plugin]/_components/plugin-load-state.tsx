'use client';

/** @tier 3 — catalogs/plugins-scoped. The plugin page where there is no plugin to show. */

import Link from 'next/link';
import { Button, EmptyState } from '@keelgate/hades';
import { APP_ROUTES } from '@keelgate/lib/routing';
import { LoadErrorAlert } from '../../../../_components/load-error-alert';

export function PluginLoadState({ status, message }: { status: number; message: string }) {
  if (status !== 404) return <LoadErrorAlert error={{ status, message }} />;
  return (
    <EmptyState
      icon="box"
      title="Plugin not found"
      description="No plugin matches this address."
      action={
        <Button asChild variant="outline">
          <Link href={APP_ROUTES.catalogs.plugins}>Back to plugins</Link>
        </Button>
      }
    />
  );
}
