'use client';

/** @tier 3 — catalogs/plugins-scoped. The plugin page where there is no plugin to show. */

import Link from 'next/link';
import { Button, EmptyState } from '@keelgate/hades';
import { LoadErrorAlert } from '../../../../_components/load-error-alert';

export function PluginLoadState({
  status,
  message,
  library,
}: {
  status: number;
  message: string;
  /** The library with the filters that led here. */
  library: string;
}) {
  if (status !== 404) return <LoadErrorAlert error={{ status, message }} />;
  return (
    <EmptyState
      page
      icon="box"
      title="Plugin not found"
      description="No plugin matches this address."
      action={
        <Button asChild variant="outline">
          <Link href={library}>Back to the library</Link>
        </Button>
      }
    />
  );
}
