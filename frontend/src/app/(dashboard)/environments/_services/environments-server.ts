import 'server-only';

import {
  getEnvironmentSizes,
  getEnvironmentSoftware,
  listEnvironments,
  listSandboxImages,
} from '@keelgate/server/environments-client';
import { listConnections } from '@keelgate/server/connections-client';
import { toEnvironmentRow } from '../_types';
import type { EnvironmentRow } from '../_types';
import type {
  ConnectionCatalogEntry,
  EnvironmentSizeReport,
  SandboxImage,
  SoftwareCatalog,
} from '@keelgate/shared/api';

export type EnvironmentsResult =
  | {
      ok: true;
      rows: EnvironmentRow[];
      /** The connection catalog, or null when it did not load. */
      connections: ConnectionCatalogEntry[] | null;
      /** Registered sandbox images, or null when the list did not load. */
      images: SandboxImage[] | null;
      /** The sizes, presets and server figures, or null when they did not load. */
      sizes: EnvironmentSizeReport | null;
      /** The software catalogue and templates, or null when they did not load. */
      software: SoftwareCatalog | null;
    }
  | { ok: false; message: string };

/** Loads the Environments page: environments, connection catalog, sandbox images, sizes and the
 * software catalogue. Only the environments are required; the form works without the rest. */
export async function fetchEnvironments(accessToken: string): Promise<EnvironmentsResult> {
  try {
    const [environments, connections, images, sizes, software] = await Promise.all([
      listEnvironments(accessToken),
      listConnections(accessToken).catch(() => null),
      listSandboxImages(accessToken).catch(() => null),
      getEnvironmentSizes(accessToken).catch(() => null),
      getEnvironmentSoftware(accessToken).catch(() => null),
    ]);
    return {
      ok: true,
      rows: environments.map(toEnvironmentRow),
      connections,
      images,
      sizes,
      software,
    };
  } catch {
    return { ok: false, message: 'Failed to load environments' };
  }
}
