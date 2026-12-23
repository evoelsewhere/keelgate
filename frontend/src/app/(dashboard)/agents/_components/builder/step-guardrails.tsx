'use client';

/** @tier 3 — agents-scoped. Builder step 5: the ceilings the platform enforces. */

import { SectionHeading, Stack } from '@keelgate/hades';
import { useBrand } from '@keelgate/theme/brand-provider';
import { useAgentBuilderContext } from '../../_context/agent-builder-context';
import { GuardrailsFields, type GuardrailValues } from '../motif/guardrail-rows';

export function StepGuardrails() {
  const { fields, setField } = useAgentBuilderContext();
  const { productName } = useBrand();

  return (
    <Stack gap="relaxed">
      <SectionHeading
        title="Guardrails"
        description={`Set the ceilings ${productName} enforces at runtime: spend, capacity and loop limits.`}
      />

      {/* GuardrailValues is a subset of BuilderFields with identical field
          names, so the setter passes straight through. */}
      <GuardrailsFields
        values={fields}
        onChange={(key: keyof GuardrailValues, value: GuardrailValues[keyof GuardrailValues]) => {
          setField(key, value);
          // Until the value is changed the create request leaves it to the service's default.
          if (key === 'capacity') setField('capacityOn', true);
          if (key === 'idleTimeoutSecs') setField('idleTimeoutOn', true);
        }}
      />
    </Stack>
  );
}
