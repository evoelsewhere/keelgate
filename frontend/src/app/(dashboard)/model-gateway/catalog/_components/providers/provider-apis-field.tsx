/** @tier 3 — model-gateway-scoped. Promote to src/components/ if a second feature needs this. */
import { Checkbox, Stack, Text } from '@keelgate/hades';
import { PROVIDER_APIS } from '../../_utils/providers';

interface ProviderApisFieldProps {
  value: string[];
  onChange: (value: string[]) => void;
}

/** The APIs a compatible endpoint serves. */
export function ProviderApisField({ value, onChange }: ProviderApisFieldProps) {
  return (
    <Stack gap="snug" role="group" aria-label="APIs it serves">
      <Text size="caption" weight="emphasis" color="muted">
        APIs it serves
      </Text>
      <Stack direction="horizontal" wrap gap="comfortable">
        {PROVIDER_APIS.map((api) => (
          <Checkbox
            key={api.value}
            checked={value.includes(api.value)}
            onChange={(on) =>
              onChange(on ? [...value, api.value] : value.filter((v) => v !== api.value))
            }
          >
            <Text as="span" size="supporting">
              {api.label}
            </Text>
          </Checkbox>
        ))}
      </Stack>
    </Stack>
  );
}
