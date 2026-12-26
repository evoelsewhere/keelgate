'use client';

/**
 * @tier 3 · agents/[slug]-scoped. What happens to a new version of the agent that no comparison
 * tried, and the notice that a gate of "warn" shows on the Evals and Versions tabs.
 */

import { useId, useState } from 'react';
import { Alert, Button, Callout, RadioGroup, RadioGroupItem, Stack, Text } from '@keelgate/hades';
import type { EvalGate, EvalsResponse } from '@keelgate/shared/api';
import { TabSection } from '../../_components/tab-section';
import { GATES } from '../../_lib/eval-words';
import { evalFailure, setGate } from '../_services/evals-api';

export function EvalGateSetting({
  agentTypeId,
  evals,
  reload,
}: {
  agentTypeId: string;
  evals: EvalsResponse;
  reload: () => Promise<unknown>;
}) {
  const id = useId();
  const [chosen, setChosen] = useState<EvalGate | null>(null);
  const [failure, setFailure] = useState<string | null>(null);
  const mayChange = evals.can_write && evals.can_try;

  async function choose(gate: EvalGate) {
    setChosen(gate);
    setFailure(null);
    const res = await setGate(agentTypeId, gate);
    if (res.ok) await reload();
    else setFailure(evalFailure(res));
    setChosen(null);
  }

  return (
    <TabSection
      title="Before a new version is saved"
      aside="A new version is one with other instructions, another model, effort or harness."
    >
      <RadioGroup
        aria-label="Before a new version is saved"
        value={chosen ?? evals.gate}
        disabled={!mayChange || chosen !== null}
        onValueChange={(value) => void choose(value as EvalGate)}
      >
        {GATES.map((gate) => (
          <Stack key={gate.value} direction="horizontal" align="start" gap="cozy">
            <RadioGroupItem
              value={gate.value}
              id={`${id}-${gate.value}`}
              aria-describedby={`${id}-${gate.value}-what`}
            />
            <Stack gap="tight" minWidth="none">
              <Text as="label" size="supporting" weight="emphasis" htmlFor={`${id}-${gate.value}`}>
                {gate.label}
              </Text>
              <Text size="caption" color="muted" id={`${id}-${gate.value}-what`}>
                {gate.sentence}
              </Text>
            </Stack>
          </Stack>
        ))}
      </RadioGroup>
      {failure && <Alert variant="error">{failure}</Alert>}
    </TabSection>
  );
}

/** Nothing unless the gate is "warn" and no comparison found the present version as good. */
export function EvalNotice({
  evals,
  onOpen,
}: {
  evals: EvalsResponse | null;
  /** Goes to the Evals tab, from another one. */
  onOpen?: () => void;
}) {
  if (!evals || evals.gate !== 'warn' || !evals.can_try) return null;
  if (evals.verdict !== '' && evals.verdict !== 'worse') return null;
  return (
    <Callout variant="warning">
      <Stack direction="horizontal" align="center" justify="between" gap="snug" wrap>
        <Text size="supporting">
          {evals.verdict === 'worse'
            ? 'The present version was found worse than the one before it.'
            : 'No comparison tried the present version.'}
        </Text>
        {onOpen && (
          <Button variant="outline" size="sm" onClick={onOpen}>
            Open evals
          </Button>
        )}
      </Stack>
    </Callout>
  );
}
