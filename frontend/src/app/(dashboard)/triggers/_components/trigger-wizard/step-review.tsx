'use client';

/** @tier 3 — triggers-scoped. Shared Review step: the configuration grouped by
 * the step that owns it, each group jumping back to its step for edits. */

import { Alert, Icon, Stack, Text, Wizard } from '@keelgate/hades';
import {
  alertOverOf,
  coalesceDraftOf,
  coalesceFrom,
  isRouted,
  joinable,
  parallelWord,
  savedCoalesce,
  startsOnAlerts,
} from './wizard-state';
import { alertOverLabel } from '../alert-over-editor';
import { PRESET_LABEL, ROUTER_NAME } from '../routing-words';
import { idleTimeoutOf } from '../idle-timeout';
import type { RoutingDraft, RoutingOptions, StepComponentProps, WizardState } from './types';

/** The Target card's rows for a routed trigger: who keelgate chooses between, and how. */
function routingRows(routing: RoutingDraft, options: RoutingOptions, joinable: boolean) {
  const joins = joinable && !routing.multiple;
  const agents = options.candidates.status === 'ready' ? options.candidates.items : [];
  const name = (id: string) => {
    const a = agents.find((x) => x.id === id);
    return a?.name?.trim() || a?.slug || id;
  };
  return [
    { label: 'Target', value: ROUTER_NAME[routing.mode === 'chat' ? 'chat' : 'decision'] },
    { label: 'Candidates', value: routing.candidateIds.map(name).join(', ') },
    { label: 'Router model', value: routing.modelId, mono: true },
    { label: 'Agents per event', value: routing.multiple ? 'Up to 3' : 'One' },
    { label: 'Confidence', value: PRESET_LABEL[routing.confidence] },
    {
      label: 'When unsure',
      value: routing.unsure === 'fallback' ? `Send to ${name(routing.fallbackId)}` : 'No run',
    },
    ...(joins
      ? [
          {
            label: 'Join open runs',
            value: routing.joinOpenRuns ? routing.joinKey.trim() || 'On' : 'Off',
            mono: routing.joinOpenRuns && routing.joinKey.trim() !== '',
          },
        ]
      : []),
  ];
}

/** The host of an address that may be half typed. */
const hostOf = (url: string) => (URL.canParse(url) && new URL(url).host) || '—';

function targetRows(state: WizardState, context: StepComponentProps['context'], joins: boolean) {
  if (state.sendsMessage)
    return state.message.channel === 'slack'
      ? [
          { label: 'Target', value: 'A message in Slack' },
          { label: 'Integration', value: state.message.integration },
          { label: 'Channel', value: state.message.slackChannel, mono: true },
        ]
      : [
          { label: 'Target', value: 'A message to a web address' },
          { label: 'Host', value: hostOf(state.message.url), mono: true },
        ];
  if (context.routing !== undefined && isRouted(state, context))
    return routingRows(state.routing, context.routing, joins);
  const agent = context.agents.find((a) => a.id === state.agentTypeId);
  return [{ label: 'Agent', value: agent?.name?.trim() || agent?.slug || '—' }];
}

export function StepReview({ state, context, definition, error, onGoTo }: StepComponentProps) {
  const configStep = definition.steps[0];

  const idle = idleTimeoutOf(state.idleTimeoutSecs);
  const alertOver = alertOverOf(state, context.sources);
  const coalesce = coalesceFrom(savedCoalesce({ coalesce: coalesceDraftOf(state), alertOver }));
  const alertRows =
    startsOnAlerts(state, context.sources) && state.overflow === 'wait'
      ? [{ label: 'When the alert is over', value: alertOverLabel(alertOver) }]
      : [];
  const coalesceRows =
    definition.apiKind === 'webhook' && state.overflow === 'wait'
      ? [
          {
            label: 'Coalescing',
            value: coalesce ? `${coalesce.key} within ${coalesce.windowSeconds}s` : 'Off',
            mono: coalesce !== undefined,
          },
        ]
      : [];

  const configRows = [
    { label: 'Name', value: state.name || '—', mono: true },
    { label: 'Kind', value: definition.title },
    ...definition
      .summarize(state, context)
      .map((r) => ({ label: r.key, value: r.value, mono: r.mono })),
  ];

  return (
    <Stack gap="comfortable">
      {error && <Alert variant="error">{error}</Alert>}

      <Wizard.ReviewStep>
        <Wizard.ReviewCard
          icon={definition.icon}
          title={configStep?.title ?? definition.title}
          onEdit={configStep && onGoTo ? () => onGoTo(configStep.id) : undefined}
          rows={configRows}
        >
          {/* The prompt is the step's one multi-line value; a chip would
              truncate it, so it gets its own block under the rows. */}
          <Stack gap="tight" paddingBlock="snug">
            <Text as="span" size="caption" color="subtle">
              {state.sendsMessage ? 'Text' : 'Prompt'}
            </Text>
            <Text size="caption" mono color="muted" preserveWhitespace>
              {state.promptTemplate ||
                (state.sendsMessage ? 'The title and the link of what happened' : '—')}
            </Text>
          </Stack>
        </Wizard.ReviewCard>

        <Wizard.ReviewCard
          icon="route"
          title="Target"
          onEdit={onGoTo ? () => onGoTo('target') : undefined}
          rows={targetRows(state, context, joinable(definition))}
        />

        <Wizard.ReviewCard
          icon="shield-check"
          title="Delivery"
          onEdit={onGoTo ? () => onGoTo('delivery') : undefined}
          rows={[
            {
              label: state.sendsMessage ? 'At the same time' : 'Overlapping runs',
              value: `${parallelWord(state.maxParallel)}, then ${state.overflow}`,
            },
            ...(state.sendsMessage
              ? []
              : [
                  { label: 'Timeout', value: `${state.timeoutSeconds}s`, mono: true },
                  {
                    label: 'Idle timeout',
                    value: idle === undefined ? 'Platform default' : `${idle} seconds`,
                  },
                ]),
            ...alertRows,
            ...coalesceRows,
            { label: 'Suppress duplicates', value: state.dedupeEnabled ? 'On' : 'Off' },
            { label: 'Auto-pause on failure', value: state.autopauseEnabled ? 'On' : 'Off' },
            ...(state.sendsMessage
              ? []
              : [
                  { label: 'Run again when cut off', value: state.runAgainOnLoss ? 'Once' : 'Off' },
                ]),
          ]}
        />
      </Wizard.ReviewStep>

      <Stack direction="horizontal" align="start" gap="snug">
        <Icon name="shield-check" size="xs" color="subtle" />
        <Text size="supporting" color="muted">
          {state.sendsMessage
            ? 'The message leaves this console: everyone in the channel or behind the address reads it. The same thing is said once an hour.'
            : "A trigger starts work as the agent it targets. Every run it starts is checked against that agent's grants before anything executes."}
        </Text>
      </Stack>
    </Stack>
  );
}
