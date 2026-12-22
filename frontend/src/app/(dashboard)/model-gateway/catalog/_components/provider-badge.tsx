import { Stack, TruncatingBadge } from '@keelgate/hades';
import { providerTitle } from '../_utils/catalog-constants';

interface ProviderBadgeProps {
  provider: string;
}

// A neutral badge: the type and the resource name are both in the label ('AWS Bedrock: aus'), as
// no colour tells the type. It truncates in a narrow column and the full label is its tooltip.
export function ProviderBadge({ provider }: ProviderBadgeProps) {
  return (
    <Stack direction="horizontal" minWidth="none">
      <TruncatingBadge label={providerTitle(provider)} variant="elevated" textColor="foreground" />
    </Stack>
  );
}
