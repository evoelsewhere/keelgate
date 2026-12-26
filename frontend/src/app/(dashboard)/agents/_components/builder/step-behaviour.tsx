'use client';

/** @tier 3 — agents-scoped. Builder step 2: system instructions, framework, model. */

import { FormField, SectionHeading, Separator, Stack, Text, Textarea } from '@keelgate/hades';
import { useAgentBuilderContext } from '../../_context/agent-builder-context';
import { FrameworkCards } from '../motif/framework-cards';
import { ModelsFailed } from '../motif/models-failed';
import { RunModelChoiceField } from '../run-model-choice-field';
import { ModelPicker } from '@keelgate/components';
import { modelsForFramework, runsOn } from '@keelgate/shared/agent-frameworks';
import type { AgentFramework } from '@keelgate/shared/api';
import { NoModels } from '../motif/no-models';

export function StepBehaviour() {
  const { fields, setField, catalogues, reloadModels } = useAgentBuilderContext();
  const models = modelsForFramework(catalogues.models, fields.framework, fields.modelId);

  function chooseFramework(framework: AgentFramework) {
    setField('framework', framework);
    const model = catalogues.models.find((m) => m.id === fields.modelId);
    if (model && !runsOn(model, framework)) setField('modelId', '');
  }

  return (
    <Stack gap="relaxed">
      <SectionHeading
        title="Behaviour"
        description="Describe how the agent should behave, then choose the model and framework it runs on."
      >
        <FormField label="System instructions" required>
          <Textarea
            value={fields.systemPrompt}
            onChange={(e) => setField('systemPrompt', e.target.value)}
            rows={5}
            resize="vertical"
            placeholder="You are a deployment assistant for the platform team. You help engineers roll out services safely. You always run policy checks before applying changes and summarise the blast radius first."
          />
        </FormField>

        <Separator />

        {/* ── Framework ──────────────────────────────────────────────────────── */}
        <Stack gap="cozy">
          <Text as="span" size="caption" weight="heavy" color="muted">
            Framework
          </Text>
          <FrameworkCards value={fields.framework} onChange={chooseFramework} />
        </Stack>

        {/* ── Model ──────────────────────────────────────────────────────────── */}
        <Stack gap="cozy">
          <Stack direction="horizontal" align="center">
            <Text as="span" size="caption" weight="heavy" color="muted">
              Model
            </Text>
            <Stack grow />
            {catalogues.status.models === 'success' && (
              <Text as="span" size="micro" color="subtle">
                {models.length} enabled for this framework
              </Text>
            )}
          </Stack>

          {catalogues.status.models === 'error' && (
            <ModelsFailed
              message={catalogues.errors.models ?? 'No answer.'}
              onRetry={() => void reloadModels()}
            />
          )}

          {catalogues.status.models === 'success' && models.length === 0 && (
            <NoModels framework={fields.framework} />
          )}
          <ModelPicker
            models={models}
            value={fields.modelId}
            onChange={(id) => setField('modelId', id)}
            effort={{
              value: fields.reasoningEffort,
              onChange: (level) => setField('reasoningEffort', level),
            }}
          />
        </Stack>

        <RunModelChoiceField
          value={fields.runModelChoice}
          onChange={(value) => setField('runModelChoice', value)}
        />
      </SectionHeading>
    </Stack>
  );
}
