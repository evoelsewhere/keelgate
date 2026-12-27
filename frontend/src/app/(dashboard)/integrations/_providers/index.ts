import { PROVIDER_LABEL } from '@keelgate/components';
import type { FormProvider, IntegrationProvider } from '@keelgate/shared/api';
import { ATLASSIAN_GUIDE } from './atlassian';
import { GITLAB_GUIDE } from './gitlab';
import { PLANE_GUIDE } from './plane';
import { SERVICENOW_GUIDE } from './servicenow';
import { SLACK_GUIDE } from './slack';
import type { ProviderGuide } from './types';

export type { ProviderGuide, SetupStep } from './types';

export const PROVIDER_GUIDES: Record<FormProvider, ProviderGuide> = {
  slack: SLACK_GUIDE,
  gitlab: GITLAB_GUIDE,
  plane: PLANE_GUIDE,
  atlassian: ATLASSIAN_GUIDE,
  servicenow: SERVICENOW_GUIDE,
};

export const isFormProvider = (provider: IntegrationProvider): provider is FormProvider =>
  provider !== 'github';

/** Whether the provider has tools alone, and its events come through a webhook trigger. */
export const withoutEvents = (provider: IntegrationProvider) =>
  isFormProvider(provider) && PROVIDER_GUIDES[provider].secret === undefined;

/** The words for a value the provider check refused. No text of the provider is in them. */
export function refusalWords(
  guide: ProviderGuide,
  { field, reason, scopes }: { field: string; reason: string; scopes?: string[] },
): string {
  const own = guide.refusals[`${field}.${reason}`];
  if (own) return own;
  const provider = PROVIDER_LABEL[guide.provider];
  switch (reason) {
    case 'missing_scope':
      return `The token lacks ${scopes?.join(', ') || 'a permission'}. Add it in ${provider} and enter the token again.`;
    case 'invalid_credential':
      return `${provider} refused this value. Copy it again.`;
    case 'not_found':
      return `${provider} found nothing by this value.`;
    case 'wrong_kind':
      return 'This is another kind of value than the field takes.';
    case 'expired':
      return `This has expired. Create a new one in ${provider}.`;
    case 'address_refused':
      return 'This address cannot be used. Use an https address with a host name. A private one needs the operator to allow it.';
    case 'unreachable':
      return `${provider} did not answer as expected. Check the address, then try again.`;
    case 'timeout':
      return `${provider} did not answer in time. Try again.`;
    case 'rate_limited':
      return `${provider} limits the calls for now. Try again in a few minutes.`;
    case 'different_account':
      return 'This belongs to another account than this integration.';
    default:
      return 'This value is missing or does not have the expected form.';
  }
}
