/** @tier 2 — keelgate-domain-aware: integration providers. Used by: integrations, profile. */

import { Icon, IconTile, type IconName } from '@keelgate/hades';
import type { IntegrationProvider } from '@keelgate/shared/api';

export const PROVIDER_LABEL: Record<IntegrationProvider, string> = {
  github: 'GitHub',
  slack: 'Slack',
  plane: 'Plane',
  gitlab: 'GitLab',
  atlassian: 'Atlassian',
  servicenow: 'ServiceNow',
};

/** What the connected account is, in the provider's own words. */
export const ACCOUNT_KIND: Record<IntegrationProvider, string> = {
  github: 'GitHub organization',
  slack: 'Slack workspace',
  plane: 'Plane workspace',
  gitlab: 'GitLab group',
  atlassian: 'Atlassian site',
  servicenow: 'ServiceNow instance',
};

/** The mark each provider shows. An Atlassian site shows Jira's, its only product with events, and
 * ServiceNow, whose mark is in no free icon set, the clipboard its template has. */
const PROVIDER_MARK: Record<IntegrationProvider, IconName> = {
  github: 'github',
  slack: 'slack',
  plane: 'plane',
  gitlab: 'gitlab',
  atlassian: 'jira',
  servicenow: 'clipboard',
};

type Size = 'sm' | 'md' | 'lg';

const ICON_SIZE = { sm: 'xs', md: 'sm', lg: 'md' } as const;

export interface ProviderLogoProps {
  provider: IntegrationProvider;
  size?: Size;
}

/** The mark of the outside system an integration connects, in a tile. */
export function ProviderLogo({ provider, size = 'md' }: ProviderLogoProps) {
  const label = PROVIDER_LABEL[provider];
  return (
    <IconTile size={size}>
      <Icon name={PROVIDER_MARK[provider]} size={ICON_SIZE[size]} label={label} />
    </IconTile>
  );
}
