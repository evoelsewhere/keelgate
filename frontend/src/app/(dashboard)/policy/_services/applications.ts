import 'server-only';

import { ApiError } from '@keelgate/server/api-error';
import { listOAuthClientItems } from '@keelgate/server/console-items';
import { loadErrorMessage } from '@keelgate/lib/load-error';
import type { ApplicationsData } from '../_components/applications-tab';

/**
 * The tenant's applications. A person without the scope is shown no tab, so a
 * failure only ever reaches someone who may read them.
 */
export async function loadApplications(accessToken: string): Promise<ApplicationsData> {
  try {
    const { items, apiAuthoring } = await listOAuthClientItems(accessToken);
    return { applications: items, apiAuthoring, error: null };
  } catch (err) {
    const status = err instanceof ApiError ? err.status : 0;
    return {
      applications: [],
      apiAuthoring: false,
      error: loadErrorMessage(status, 'applications'),
    };
  }
}
