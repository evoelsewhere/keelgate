/** @tier 3 — agents-scoped motif: shared between the builder wizard and the detail Configuration tab. */

import { Text } from '@keelgate/hades';
import { FRAMEWORK_LABELS, FRAMEWORK_PROVIDERS } from '@keelgate/shared/agent-frameworks';

/** Said in place of an empty list of models. */
export function NoModels({ framework }: { framework: string }) {
  const provider = FRAMEWORK_PROVIDERS[framework];
  return (
    <Text size="supporting" color="muted">
      No model is enabled for {FRAMEWORK_LABELS[framework] ?? framework}.
      {provider && ` An administrator adds one in Models, under Add provider, ${provider}.`}
    </Text>
  );
}
