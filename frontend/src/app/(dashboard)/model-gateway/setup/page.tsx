// RSC: reads what the person may give a key, so "Create key" can open the wizard here.

import { getSession, isSessionValid } from '@keelgate/server/session';
import { createToken } from '../_actions/tokens';
import { loadScopeOptions } from '../_services/scope-options';
import { fetchEffectiveScopes, fetchVocabulary } from '../../policy/_services/policy-server';
import { SetupTab } from '../_components/setup-tab';

export default async function SetupPage({
  searchParams,
}: {
  searchParams: Promise<{ tool?: string }>;
}) {
  const { tool } = await searchParams;
  const session = await getSession();

  let scopes: string[] | null = null;
  let scopeOptions;
  if (isSessionValid(session)) {
    const result = await fetchEffectiveScopes(session.accessToken);
    if (result.ok) {
      scopes = result.data.scopes;
      scopeOptions = await loadScopeOptions(scopes, () =>
        fetchVocabulary(session.accessToken, session.tenantId),
      );
    }
  }

  return (
    <SetupTab initialTool={tool} scopes={scopes} scopeOptions={scopeOptions} create={createToken} />
  );
}
