// RSC: loads the tenant's sources of skills and plugins.

import { loadErrorMessage } from '@keelgate/lib/load-error';
import { getSession, isSessionValid } from '@keelgate/server/session';
import { SourcesPage } from '../_components/sources-page';
import { loadSources } from '../_services/skills-server';

export default async function SourcesRoute() {
  const session = await getSession();
  const result = isSessionValid(session)
    ? await loadSources(session.accessToken)
    : { ok: false as const, status: 401, message: loadErrorMessage(401, 'the sources') };
  return (
    <SourcesPage
      sources={result.ok ? result.data : []}
      error={result.ok ? null : { status: result.status, message: result.message }}
    />
  );
}
