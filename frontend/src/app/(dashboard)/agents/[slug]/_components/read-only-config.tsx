'use client';

/**
 * @tier 3 — agents/[slug]-scoped. The Configure sections for a person who may not change the
 * agent, or for one authored in git: the same values, as facts instead of disabled controls.
 */

import { FactList, Stack, Text } from '@keelgate/hades';
import type { Fact } from '@keelgate/hades';
import { EffectiveAccessPanel, Branded } from '@keelgate/components';
import { FRAMEWORK_LABELS } from '../../_components/motif/framework-cards';
import { ACTS_AS } from '../../_components/motif/identity-mode-cards';
import {
  budgetWords,
  connectionWords,
  loopWords,
  networkWords,
  runBudgetWords,
} from '../../_lib/config-words';
import { EFFORT_LABELS } from '@keelgate/shared/reasoning-effort';
import type { AgentTypeRow } from '../../_types';
import type { useAgentConfiguration } from '../_hooks/use-agent-configuration';
import {
  RUN_MODEL_CHOICE_LABEL,
  RUN_MODEL_CHOICES,
} from '../../_components/run-model-choice-field';

type Configuration = ReturnType<typeof useAgentConfiguration>;

export type FactSection = 'identity' | 'behaviour' | 'tools' | 'network' | 'guardrails';

const FACT_SECTIONS: FactSection[] = ['identity', 'behaviour', 'tools', 'network', 'guardrails'];

export const isFactSection = (id: string): id is FactSection =>
  (FACT_SECTIONS as string[]).includes(id);

/** A value too long for a column: a heading over lines of text. */
function Lines({ label, lines, empty }: { label: string; lines: string[]; empty: string }) {
  return (
    <Stack gap="tight">
      <Text size="supporting" color="muted">
        {label}
      </Text>
      {lines.length === 0 ? (
        <Text size="supporting">{empty}</Text>
      ) : (
        lines.map((line) => (
          <Text key={line} mono size="caption" style={{ overflowWrap: 'anywhere' }}>
            {line}
          </Text>
        ))
      )}
    </Stack>
  );
}

function environmentNames(cfg: Configuration): string {
  if (cfg.environments.length === 0) return 'None';
  if (cfg.environmentCatalogue.status === 'loading') return 'Loading environments.';
  return cfg.environments
    .map((attached) => {
      const name =
        cfg.environmentCatalogue.data.find((e) => e.id === attached.environment_id)?.name ??
        'Deleted environment';
      return attached.is_default && cfg.environments.length > 1 ? `${name} (default)` : name;
    })
    .join(', ');
}

export function ReadOnlyConfig({
  section,
  agent,
  cfg,
}: {
  section: FactSection;
  agent: AgentTypeRow;
  cfg: Configuration;
}) {
  if (section === 'identity') {
    const facts: Fact[] = [
      { label: 'Display name', value: cfg.name },
      { label: 'Description', value: cfg.description || 'None' },
      { label: 'Slug', value: agent.slug, mono: true, copy: agent.slug },
      { label: 'Acts as', value: ACTS_AS[agent.identityMode] },
    ];
    return <FactList facts={facts} />;
  }

  if (section === 'behaviour') {
    const model = cfg.models.find((m) => m.id === cfg.modelId);
    return (
      <Stack gap="comfortable">
        <FactList
          facts={[
            {
              label: 'Framework',
              value: (
                <Branded name={cfg.framework}>
                  {FRAMEWORK_LABELS[cfg.framework] ?? cfg.framework}
                </Branded>
              ),
            },
            {
              label: 'Model',
              value: model?.display_name || cfg.modelId || 'Not set',
              mono: !model?.display_name,
            },
            ...(cfg.reasoningEffort
              ? [{ label: 'Effort', value: EFFORT_LABELS[cfg.reasoningEffort] }]
              : []),
            { label: RUN_MODEL_CHOICE_LABEL, value: RUN_MODEL_CHOICES[cfg.runModelChoice] },
          ]}
        />
        <Stack gap="tight">
          <Text size="supporting" color="muted">
            System instructions
          </Text>
          <Text size="supporting" preserveWhitespace>
            {cfg.systemPrompt || 'Not set'}
          </Text>
        </Stack>
      </Stack>
    );
  }

  if (section === 'tools') {
    return (
      <Stack gap="comfortable">
        <Lines label="MCP tools" lines={cfg.mcpTools} empty="None. It cannot call any tool." />
        <Lines label="Connections" lines={cfg.connectors.map(connectionWords)} empty="None" />
      </Stack>
    );
  }

  if (section === 'network') {
    return (
      <Stack gap="comfortable">
        <FactList
          facts={[
            { label: 'Hosts', value: networkWords(cfg.connectivityMode, cfg.connectivityHosts) },
            { label: 'Environments', value: environmentNames(cfg) },
          ]}
        />
        <EffectiveAccessPanel
          access={cfg.effectiveAccess}
          loading={!cfg.effectiveAccess && !cfg.accessError}
          error={cfg.accessError}
        />
      </Stack>
    );
  }

  const limits = cfg.loopGuardrails;
  return (
    <FactList
      facts={[
        {
          label: 'Agent budget',
          value: budgetWords(
            cfg.budgets.agentBudgetOn ? cfg.budgets.agentBudgetUsd : '',
            cfg.budgets.agentBudgetCadence,
          ),
        },
        {
          label: 'Run budget',
          value: runBudgetWords(cfg.budgets.runBudgetOn ? cfg.budgets.runBudgetUsd : ''),
        },
        { label: 'Capacity', value: `${cfg.maxConcurrentRuns} runs at once` },
        {
          label: 'Idle timeout',
          value: cfg.idleTimeoutOn ? `${cfg.idleTimeoutInput} seconds` : 'Platform default',
        },
        {
          label: 'Repeated calls',
          value: loopWords(
            limits.repeatedCallOn,
            limits.repeatedCallWarn,
            limits.repeatedCallPause,
          ),
        },
        {
          label: 'Wait loops',
          value: loopWords(limits.waitRearmOn, limits.waitRearmWarn, limits.waitRearmPause),
        },
      ]}
    />
  );
}
