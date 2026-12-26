'use client';

/**
 * @tier 3 · agents/[slug]-scoped. Why the agent's gate holds a version back, and the reason a person
 * gives to save it all the same. Used by the Configure modal and by "Use the new version".
 */

import { FormField, Stack, Text, Textarea } from '@keelgate/hades';
import type { TrialVerdict } from '@keelgate/shared/api';

export function UntriedReason({
  verdict,
  value,
  onChange,
}: {
  verdict: TrialVerdict;
  value: string;
  onChange: (reason: string) => void;
}) {
  return (
    <Stack gap="cozy" minWidth="none">
      <Text size="supporting" role="alert">
        {verdict === 'worse'
          ? 'A comparison found this version worse than the one in use.'
          : verdict === 'unsure'
            ? 'A comparison could not tell whether this version is worse.'
            : 'No comparison tried this version.'}
      </Text>
      <FormField label="Reason to save it all the same" hint="It is recorded with your name.">
        <Textarea
          resize="vertical"
          rows={2}
          value={value}
          onChange={(e) => onChange(e.target.value)}
        />
      </FormField>
    </Stack>
  );
}
