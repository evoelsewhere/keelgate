'use client';

/** @tier 3 — agents-scoped. The builder's last step: a group for each step's answers, with a way back. */

import { useMemo, useState } from 'react';
import { Alert, Button, SectionHeading, Separator, Stack, Text, Wizard } from '@keelgate/hades';
import { brandIcon } from '@keelgate/components';
import { useBrand } from '@keelgate/theme/brand-provider';
import { useAgentBuilderContext } from '../../_context/agent-builder-context';
import { BUILDER_STEPS } from '../../_hooks/use-agent-builder';
import { FRAMEWORK_LABELS } from '../motif/framework-cards';
import { ACTS_AS } from '../motif/identity-mode-cards';
import {
  budgetWords,
  connectionWords,
  loopWords,
  networkWords,
  runBudgetWords,
  toolWords,
} from '../../_lib/config-words';
import { agentBudgetErrors } from '../../_lib/budgets';
import { plural } from '@keelgate/utils';
import { EFFORT_LABELS } from '@keelgate/shared/reasoning-effort';
import { REPOSITORY_SETTING } from '../repository-content';
import { pluginKey, pluginsOf } from '../../../catalogs/_components/bundle-items';
import { distinctSkillCount } from '../agent-skills-section';
import { RUN_MODEL_CHOICE_LABEL, RUN_MODEL_CHOICES } from '../run-model-choice-field';

export function StepReview() {
  const { fields, catalogues, goTo, createBlockers, submitError } = useAgentBuilderContext();
  const { productName } = useBrand();
  // Each card edits the step that owns its fields, found by key so a new step needs no change here.
  const edit = (key: (typeof BUILDER_STEPS)[number]['key']) => () =>
    goTo(BUILDER_STEPS.findIndex((s) => s.key === key));

  const model = catalogues.models.find((m) => m.id === fields.modelId);
  const environmentsSummary = useMemo(() => {
    if (fields.environments.length === 0) return `None. Runs on the ${productName} base image.`;
    if (catalogues.status.environments === 'loading') return 'Loading environments.';
    const name = (id: string) =>
      catalogues.environments.find((e) => e.id === id)?.name ?? 'Deleted environment';
    const def = fields.environments.find((e) => e.is_default);
    const names = fields.environments.map((e) => name(e.environment_id)).join(', ');
    return fields.environments.length > 1 && def
      ? `${names} (default: ${name(def.environment_id)})`
      : names;
  }, [fields.environments, catalogues.environments, catalogues.status.environments, productName]);
  const budgetErrors = agentBudgetErrors(fields);
  const tools =
    fields.mcpTools.length === 0 ? 'None. It cannot call any tool.' : toolWords(fields.mcpTools);
  const connections = fields.connectors.map(connectionWords).join('; ') || 'None';

  // "Code review kit, Office documents (7 skills)", counting a skill in two bundles once.
  const chosen = catalogues.bundles.filter((b) => fields.bundles.includes(b.slug));
  const skillCount = distinctSkillCount(catalogues.bundles, fields.bundles);
  const pluginCount = new Set(chosen.flatMap(pluginsOf).map(pluginKey)).size;
  const items = [
    ...(pluginCount ? [plural(pluginCount, 'plugin', 'plugins')] : []),
    plural(skillCount, 'skill', 'skills'),
  ].join(', ');
  const bundlesSummary =
    catalogues.status.bundles !== 'success' && fields.bundles.length
      ? fields.bundles.join(', ')
      : chosen.length
        ? `${chosen.map((b) => b.name).join(', ')} (${items})`
        : 'None';

  return (
    <Stack gap="relaxed">
      <SectionHeading
        title="Review & create"
        description="Confirm the configuration and create the agent. Nothing exists until you do."
      />

      {createBlockers.length > 0 && <Alert variant="warning">{createBlockers.join(' ')}</Alert>}
      {submitError && <Alert variant="error">{submitError}</Alert>}

      <Wizard.ReviewStep>
        <Wizard.ReviewCard
          icon="user"
          title="Who it is"
          onEdit={edit('identity')}
          rows={[
            { label: 'Name', value: fields.name || 'Not set' },
            { label: 'Slug', value: fields.slug || 'Not set', mono: fields.slug.length > 0 },
            {
              label: 'Factory',
              value: catalogues.factories.find((f) => f.id === fields.factoryId)?.name ?? 'General',
            },
            { label: 'Acts as', value: ACTS_AS[fields.identityMode] },
          ]}
        />
        <Wizard.ReviewCard
          icon="bot"
          title="How it behaves"
          onEdit={edit('behaviour')}
          rows={[
            {
              label: 'Model',
              value: model ? `${model.display_name || model.id} on ${model.owned_by}` : 'Not set',
            },
            ...(fields.reasoningEffort
              ? [{ label: 'Effort', value: EFFORT_LABELS[fields.reasoningEffort] }]
              : []),
            ...(fields.runModelChoice === 'fixed'
              ? [{ label: RUN_MODEL_CHOICE_LABEL, value: RUN_MODEL_CHOICES.fixed }]
              : []),
            {
              label: 'Framework',
              value: FRAMEWORK_LABELS[fields.framework] ?? fields.framework,
              icon: brandIcon(fields.framework),
            },
          ]}
        >
          <Instructions text={fields.systemPrompt} />
        </Wizard.ReviewCard>
        <Wizard.ReviewCard
          icon="library"
          title="Skills and plugins"
          onEdit={edit('skills')}
          rows={[
            { label: 'Bundles', value: bundlesSummary },
            {
              label: REPOSITORY_SETTING,
              value:
                fields.repositoryContent === null
                  ? "The organization's default"
                  : fields.repositoryContent
                    ? 'On'
                    : 'Off',
            },
          ]}
        />
        <Wizard.ReviewCard
          icon="wrench"
          title="What it can use"
          onEdit={edit('tools')}
          rows={[{ label: 'MCP tools', value: tools }]}
        >
          {/* The scopes belong to the row above, so the other rows come after them. */}
          {fields.mcpTools.length > 0 && (
            <Stack gap="tight" paddingBottom="snug">
              {fields.mcpTools.map((scope) => (
                <Text
                  key={scope}
                  mono
                  size="caption"
                  color="muted"
                  style={{ overflowWrap: 'anywhere' }}
                >
                  {scope}
                </Text>
              ))}
            </Stack>
          )}
          <Row label="Connections" value={connections} />
          <Row
            label="Hosts"
            value={networkWords(fields.connectivityMode, fields.connectivityHosts)}
          />
          <Row label="Environments" value={environmentsSummary} />
        </Wizard.ReviewCard>
        <Wizard.ReviewCard
          icon="shield"
          title="Limits"
          onEdit={edit('guardrails')}
          rows={[
            {
              label: 'Agent budget',
              value: budgetErrors.agentBudget
                ? 'Not a valid amount'
                : budgetWords(
                    fields.agentBudgetOn ? fields.agentBudgetUsd : '',
                    fields.agentBudgetCadence,
                  ),
            },
            {
              label: 'Run budget',
              value: budgetErrors.runBudget
                ? 'Not a valid amount'
                : runBudgetWords(fields.runBudgetOn ? fields.runBudgetUsd : ''),
            },
            {
              label: 'Capacity',
              value: fields.capacityOn ? `${fields.capacity} runs at once` : 'Platform default',
            },
            {
              label: 'Idle timeout',
              value: fields.idleTimeoutOn
                ? `${fields.idleTimeoutSecs} seconds`
                : 'Platform default',
            },
            {
              label: 'Repeated calls',
              value: loopWords(
                fields.repeatedCallOn,
                fields.repeatedCallWarn,
                fields.repeatedCallPause,
              ),
            },
            {
              label: 'Wait loops',
              value: loopWords(fields.waitRearmOn, fields.waitRearmWarn, fields.waitRearmPause),
            },
          ]}
        />
      </Wizard.ReviewStep>
    </Stack>
  );
}

/** A further row of a review card, after content that belongs to the row before it. */
function Row({ label, value }: { label: string; value: string }) {
  return (
    <Stack gap="none">
      <Separator />
      <Stack direction="horizontal" align="center" gap="comfortable" paddingBlock="snug">
        <Text as="span" size="caption" color="subtle">
          {label}
        </Text>
        <Stack grow />
        <Text as="span" size="caption" align="end">
          {value}
        </Text>
      </Stack>
    </Stack>
  );
}

/** Instructions longer than this, or than six lines, are folded. */
const LONG_TEXT = 400;

/** The instructions as written: the first six lines, the rest on request. */
function Instructions({ text }: { text: string }) {
  const [all, setAll] = useState(false);
  const long = text.split('\n').length > 6 || text.length > LONG_TEXT;
  return (
    <Stack gap="tight" align="start" paddingTop="snug">
      <Text as="span" size="caption" color="subtle">
        Instructions
      </Text>
      <Text
        size="caption"
        color={text ? 'foreground' : 'subtle'}
        preserveWhitespace
        {...(long &&
          !all && {
            style: {
              display: '-webkit-box',
              WebkitLineClamp: 6,
              WebkitBoxOrient: 'vertical',
              overflow: 'hidden',
            },
          })}
      >
        {text || 'Not set'}
      </Text>
      {long && (
        <Button variant="ghost" size="sm" aria-expanded={all} onClick={() => setAll((a) => !a)}>
          {all ? 'Show less' : 'Show all'}
        </Button>
      )}
    </Stack>
  );
}
