// RSC: reads what the person may give a key and the models a tool could use.

import { getSession, isSessionValid } from '@keelgate/server/session';
import { createToken } from '../_actions/tokens';
import { toSetupModels, type SetupModel } from '../_lib/setup-options';
import { fetchRawModelsFromGateway } from '../_services/models-server';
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
  let models: SetupModel[] | null = null;
  if (isSessionValid(session)) {
    const [result, listed] = await Promise.all([
      fetchEffectiveScopes(session.accessToken),
      fetchRawModelsFromGateway(session.accessToken, ['chat']),
    ]);
    if (listed.ok) models = toSetupModels(listed.models);
    if (result.ok) {
      scopes = result.data.scopes;
      scopeOptions = await loadScopeOptions(scopes, () =>
        fetchVocabulary(session.accessToken, session.tenantId),
      );
    }
  }

  return (
    <SetupTab
      initialTool={tool}
      scopes={scopes}
      scopeOptions={scopeOptions}
      models={models}
      create={createToken}
    />
  );
}
