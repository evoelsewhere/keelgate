/**
 * The agent name in an agent principal ID, for example `agent:example/ci-failure-investigator`
 * gives `ci-failure-investigator`. The ID is `agent:<tenant>/<name>`. Returns undefined for
 * anything that is not an agent principal ID.
 */
export function agentNameFromPrincipalId(principalId: string): string | undefined {
  if (!principalId.startsWith('agent:')) return undefined;
  const [tenant, name, ...rest] = principalId.slice('agent:'.length).split('/');
  return tenant && name && rest.length === 0 ? name : undefined;
}
