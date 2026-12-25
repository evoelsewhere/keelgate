'use client';

/** @tier 3 — environments-scoped. Client boundary holding the server-fetched rows. */

import type {
  ConnectionCatalogEntry,
  EnvironmentSizeReport,
  SandboxImage,
  SoftwareCatalog,
} from '@keelgate/shared/api';
import { EnvironmentsPage } from './environments-page';
import type { EnvironmentRow } from '../_types';

interface EnvironmentsShellProps {
  initialRows: EnvironmentRow[];
  connections: ConnectionCatalogEntry[] | null;
  images: SandboxImage[] | null;
  sizes: EnvironmentSizeReport | null;
  software: SoftwareCatalog | null;
  initialError: string | null;
}

export function EnvironmentsShell({
  initialRows,
  connections,
  images,
  sizes,
  software,
  initialError,
}: EnvironmentsShellProps) {
  return (
    <EnvironmentsPage
      rows={initialRows}
      connections={connections}
      images={images}
      sizes={sizes}
      software={software}
      error={initialError}
    />
  );
}
