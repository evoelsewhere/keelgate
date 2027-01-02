'use client';

import { useEffect } from 'react';

/** @tier 3 · triggers-scoped. The webhook and chat command kinds: an external
 * system posts a signed event to a keelgate endpoint. One module, two registry
 * entries told apart by the source category the API reports. Step, review
 * rows, draft, done block. */

import Link from 'next/link';
import {
  Anchor,
  CopyButton,
  FormField,
  Grid,
  Icon,
  Input,
  RadioCard,
  RadioGroup,
  SectionLabel,
  Stack,
  Text,
  FieldRow,
} from '@keelgate/hades';
import { useBrand } from '@keelgate/theme/brand-provider';
import { useIntegrationSummaries } from '@keelgate/components';
import { APP_ROUTES } from '@keelgate/lib/routing';
import type { ListeningCategory, SourceCategory } from '../../../_types';
import {
  DEFAULT_MAX_PARALLEL,
  describeMatchCondition,
  matchConditionFrom,
  matchContainsFrom,
  alertOverOf,
  coalesceDraftOf,
  coalesceFrom,
  savedCoalesce,
  senderRestrictionFrom,
  splitIds,
  unknownFieldHint,
  VALID,
  validateFilters,
  validateNamedPromptStep,
} from '../wizard-state';
import { PromptField, TriggerNameField } from '../../trigger-fields';
import { schemaCatalog } from '../field-catalog';
import { EventFiltersSection } from '../../event-filters-section';
import { DataBlockPreview } from '../../data-block-preview';
import { SenderRestrictionEditor } from '../../sender-restriction-editor';
import { useSourceCatalog } from '../../use-source-catalog';
import { IntegrationNote, sourceDescription } from '../../integration-source';
import { endpointFor } from '../../../_lib/endpoints';
import { chatConversationKey, chatEventLabel, firstUnknownChatField } from '../../../_lib/chat';
import { placeholderKeys } from '../../../_lib/field-path';
import {
  NEW_SOURCE_PROVIDERS,
  PROVIDERS,
  providerName,
  SENDER_ID_EXAMPLE,
  WEBHOOK_GROUPS,
} from '../../../_lib/providers';
import {
  defaultEventType,
  fixedEventType,
  GENERIC_PROVIDER,
  genericConfigFrom,
  genericDraftHint,
  googleTrustOf,
  pastesSecret,
  VERIFICATION_METHODS,
} from '../../../_lib/generic-source';
import { ALERT_PROVIDER, alertDraftOf, takesVerification } from '../../../_lib/alert-source';
import { chosenTemplate, refill, templateIcon, templateValue } from '../../../_lib/source-template';
import { filtersFromMatchCondition } from '../../trigger-edit';
import type { SourceTemplate } from '@keelgate/shared/api';
import { listeningCategoryOf } from '../../../_types';
import { GenericSourceSetup } from './generic-source-setup';
import { DeleteSource } from './delete-source';
import { FirstDelivery } from '../first-delivery';
import { TemplateSetup } from '../template-setup';
import { useSourceTemplates } from '../use-source-templates';
import { NEW_SOURCE } from '../types';
import { MessageSwitch } from '../../message-target';
import type {
  DoneContentProps,
  StepComponentProps,
  TriggerKindDefinition,
  WizardContext,
  WizardState,
} from '../types';

// A new source or provider has its own events, fields and senders.
const RESET_EVENT = {
  eventType: '',
  eventFields: null,
  eventFieldsFailed: false,
  filters: [],
  senders: { ids: '', roles: [] },
};

/** The copy that differs between the two kinds. */
interface SourceKindCopy {
  namePlaceholder: string;
  nameHint: string;
  sourceLabel: string;
  sourceHelp: (productName: string) => string;
  filtersHelp: string;
  promptPlaceholder: string;
  /** What arrives on the source, in prompt and validation copy. */
  arrivals: string;
}

// Example prompt for sources with no schema. It uses the meta fields every delivery carries.
const GENERIC_PROMPT_PLACEHOLDER =
  'Handle the {{ meta.event_type }} delivery from {{ meta.source }}.';

// Every alert tool fills these fields, so one prompt serves them all.
const ALERT_PROMPT_PLACEHOLDER =
  'Look into {{ alert.title }} on {{ alert.resource }}, severity {{ alert.severity }}. The alert: {{ alert.url }}';

const COPY: Record<ListeningCategory, SourceKindCopy> = {
  webhook: {
    namePlaceholder: 'triage-alerts',
    nameHint: 'Shown in the triggers list and on every delivery.',
    sourceLabel: 'Webhook source',
    sourceHelp: (productName) =>
      `The ${productName} endpoint your provider posts events to. Triggers listen on a source; several triggers can share one.`,
    filtersHelp: 'Only deliveries matching every filter start a run. Values are alternatives.',
    promptPlaceholder: GENERIC_PROMPT_PLACEHOLDER,
    arrivals: 'deliveries',
  },
  chat: {
    namePlaceholder: 'answer-mentions',
    nameHint: 'Shown in the triggers list and on every message it receives.',
    sourceLabel: 'Chat source',
    sourceHelp: (productName) =>
      `The chat app that sends messages to ${productName}. Triggers listen on a source; several triggers can share one.`,
    filtersHelp:
      'Only messages matching every filter start a run. A filter on conversation.id limits it to chosen channels. Values are alternatives.',
    promptPlaceholder:
      'Answer {{ text }} from {{ user.id }}. Reply in thread {{ thread.id }} of conversation {{ conversation.id }}.',
    arrivals: 'messages',
  },
};

/** The provider whose schema the step reads: the chosen source's, or the new source's. */
function catalogProvider(state: WizardState, sources: { id: string; provider: string }[]) {
  if (state.sourceChoice === NEW_SOURCE) return state.newSourceProvider;
  return sources.find((s) => s.id === state.sourceChoice)?.provider ?? '';
}

/** The sources a kind lists: chat sources for a chat command, alert tools and all others for a webhook. */
function ownSources(context: WizardContext, category: ListeningCategory) {
  return context.sources.filter((s) => listeningCategoryOf(s.category) === category);
}

/**
 * Items under the title of their group. One group alone needs no title, and a
 * chat source has none.
 */
function groupByCategory<T extends { category?: SourceCategory }>(
  items: readonly T[],
): { title?: string; items: T[] }[] {
  const groups = WEBHOOK_GROUPS.map(({ category, title }) => ({
    title,
    items: items.filter((i) => i.category === category),
  })).filter((g) => g.items.length > 0);
  return groups.length > 1 ? groups : items.length > 0 ? [{ items: [...items] }] : [];
}

/** Whether a new source's verification is set up by hand, on this step. */
function setUpByHand(state: WizardState): boolean {
  return state.newSourceTemplate === null && takesVerification(state.newSourceProvider);
}

/** The settings a new source is created from, without those its provider does not take. */
function setupDraftOf(state: WizardState) {
  return state.newSourceProvider === ALERT_PROVIDER
    ? alertDraftOf(state.newSourceGeneric)
    : state.newSourceGeneric;
}

/**
 * The event type a trigger starts with on a source: `webhook` for a generic
 * source that has no event type location, since every delivery carries it.
 */
function startingEventType(
  state: WizardState,
  sources: { id: string; provider: string; config?: Record<string, unknown> }[],
  sourceChoice: string,
  provider: string,
): string {
  if (sourceChoice === NEW_SOURCE)
    return provider === GENERIC_PROVIDER
      ? defaultEventType(state.newSourceGeneric.eventLocation)
      : '';
  const source = sources.find((s) => s.id === sourceChoice);
  return source === undefined ? '' : (fixedEventType(source.provider, source.config) ?? '');
}

function categoryOf(definition: TriggerKindDefinition): ListeningCategory {
  return definition.sourceCategory ?? 'webhook';
}

/** A link to the Integrations page, where GitHub, Slack, Plane, GitLab and Atlassian sources come from. */
function IntegrationsLink() {
  return (
    <Anchor asChild size="inherit">
      <Link href={APP_ROUTES.integrations.list}>Integrations</Link>
    </Anchor>
  );
}

function StepSource({ state, patch, context, definition }: StepComponentProps) {
  const { ingestHost } = context;
  const category = categoryOf(definition);
  const copy = COPY[category];
  const sources = ownSources(context, category);
  const chosen = sources.find((s) => s.id === state.sourceChoice);
  const { productName } = useBrand();
  const integrations = useIntegrationSummaries();
  // A chat source comes from a declared Integration. The wizard creates none.
  const createsSources = category === 'webhook' && context.allowNewSource !== false;
  const catalog = useSourceCatalog(
    catalogProvider(state, sources),
    state.sourceChoice === NEW_SOURCE ? '' : state.sourceChoice,
    state.eventType,
  );
  const fields = schemaCatalog(catalog.fields);
  // A generic source has no schema: event types and field paths are typed.
  const schemaless = category === 'webhook' && catalog.schemaless;
  const alertSource =
    (state.sourceChoice === NEW_SOURCE
      ? PROVIDERS.find((p) => p.id === state.newSourceProvider)?.category
      : chosen?.category) === 'alert';
  // Pressing a choice that is made already changes nothing: a card reports every press.
  const chooseSource = (sourceChoice: string) => {
    if (sourceChoice === state.sourceChoice) return;
    const template =
      sourceChoice === NEW_SOURCE
        ? chosenTemplate(state.newSourceTemplate, state.newSourceTemplateTrigger)
        : null;
    patch({
      sourceChoice,
      ...RESET_EVENT,
      eventType:
        template?.trigger.event_type ??
        startingEventType(state, sources, sourceChoice, state.newSourceProvider),
      filters: filtersFromMatchCondition(template?.trigger.match_condition),
    });
  };
  const { templates, failed: templatesFailed } = useSourceTemplates(createsSources);
  const providerCards = [
    ...templates.map((t) => ({
      value: templateValue(t.id),
      icon: templateIcon(t),
      name: t.name,
      description: t.description,
      category: PROVIDERS.find((p) => p.id === t.source.provider)?.category,
    })),
    ...NEW_SOURCE_PROVIDERS.map((p) => ({ ...p, value: p.id })),
  ];
  // What a card or one of a template's triggers changes, and what a person typed stays.
  const startFrom = (template: SourceTemplate | null, triggerName: string, provider: string) => {
    const from = chosenTemplate(state.newSourceTemplate, state.newSourceTemplateTrigger);
    const to = chosenTemplate(template, triggerName);
    patch({
      newSourceProvider: provider,
      newSourceTemplate: template,
      newSourceTemplateTrigger: to?.trigger.name ?? '',
      newSourceSecret: '',
      ...RESET_EVENT,
      ...refill(state, from, to),
      eventType: to?.trigger.event_type ?? startingEventType(state, sources, NEW_SOURCE, provider),
      filters: filtersFromMatchCondition(to?.trigger.match_condition),
      ...(to?.trigger.alert_over !== undefined && { alertOver: to.trigger.alert_over }),
      ...(to?.trigger.max_parallel !== undefined
        ? { maxParallel: to.trigger.max_parallel }
        : state.maxParallel === from?.trigger.max_parallel && {
            maxParallel: DEFAULT_MAX_PARALLEL,
          }),
    });
  };
  const providerCard =
    state.newSourceTemplate === null
      ? state.newSourceProvider
      : templateValue(state.newSourceTemplate.id);
  const chooseProvider = (value: string) => {
    if (value === providerCard) return;
    const template = templates.find((t) => templateValue(t.id) === value) ?? null;
    startFrom(template, '', template?.source.provider ?? value);
  };
  const chooseStart = (name: string) => {
    if (name !== state.newSourceTemplateTrigger)
      startFrom(state.newSourceTemplate, name, state.newSourceProvider);
  };
  const loadedPaths = catalog.fieldsReady ? catalog.fields.map((f) => f.path).join('\n') : null;

  // A chat trigger's fields are checked before create, since the backend
  // refuses any other field once a new source may already exist.
  const fieldsFailed = state.eventType !== '' && catalog.error !== null;
  useEffect(() => {
    if (category !== 'chat') return;
    if (loadedPaths !== null)
      patch({ eventFields: loadedPaths.split('\n'), eventFieldsFailed: false });
    else if (fieldsFailed) patch({ eventFieldsFailed: true });
  }, [category, loadedPaths, fieldsFailed, patch]);

  const eventName = category === 'chat' ? chatEventLabel(state.eventType) : state.eventType;

  return (
    <Stack gap="relaxed">
      <TriggerNameField
        value={state.name}
        onChange={(name) => patch({ name })}
        hint={copy.nameHint}
        placeholder={copy.namePlaceholder}
      />

      <Stack gap="cozy">
        <Stack gap="tight">
          <SectionLabel>Deliver to</SectionLabel>
          <Text size="caption" color="subtle">
            {copy.sourceHelp(productName)}
          </Text>
        </Stack>
        <RadioGroup
          value={state.sourceChoice}
          onValueChange={chooseSource}
          aria-label={copy.sourceLabel}
        >
          <Stack gap="cozy">
            {groupByCategory(sources).map(({ title, items }) => (
              <Stack key={title ?? 'all'} gap="snug">
                {title !== undefined && (
                  <Text size="caption" color="subtle">
                    {title}
                  </Text>
                )}
                <Grid cols={{ base: 1, sm: 2 }} gap="cozy">
                  {items.map((s) => (
                    <RadioCard
                      key={s.id}
                      value={s.id}
                      selected={state.sourceChoice === s.id}
                      onSelect={chooseSource}
                      icon={PROVIDERS.find((p) => p.id === s.provider)?.icon ?? definition.icon}
                      title={s.name}
                      description={sourceDescription(s, integrations)}
                    />
                  ))}
                </Grid>
              </Stack>
            ))}
            {createsSources && (
              <Grid cols={{ base: 1, sm: 2 }} gap="cozy">
                <RadioCard
                  value={NEW_SOURCE}
                  selected={state.sourceChoice === NEW_SOURCE}
                  onSelect={chooseSource}
                  icon="plus"
                  title="New source"
                  description="Register a new origin that posts to this endpoint."
                />
              </Grid>
            )}
          </Stack>
        </RadioGroup>
        {createsSources
          ? !sources.some((s) => s.provider === 'github') && (
              <Text size="caption" color="subtle">
                GitHub sources come from a GitHub integration. <IntegrationsLink />
              </Text>
            )
          : sources.length === 0 && (
              <Text size="caption" color="subtle">
                {category === 'webhook' ? (
                  'There is no source yet. Ask an admin to add one: every factory can listen on it.'
                ) : (
                  <>
                    Add a Slack integration to use chat commands. <IntegrationsLink />
                  </>
                )}
              </Text>
            )}
        {chosen?.integration ? (
          <IntegrationNote
            integration={chosen.integration}
            provider={chosen.provider}
            displayName={integrations.get(chosen.integration)?.displayName}
          />
        ) : (
          // A source that does not exist yet has no request URL to show.
          chosen !== undefined && (
            <Text size="micro" mono color="subtle" truncate>
              {endpointFor(ingestHost, chosen.id)}
            </Text>
          )
        )}
        {chosen !== undefined && context.sourceRemoval !== undefined && (
          <DeleteSource
            key={chosen.id}
            source={chosen}
            removal={context.sourceRemoval}
            onDeleted={() => patch({ sourceChoice: '', ...RESET_EVENT })}
          />
        )}
      </Stack>

      {state.sourceChoice === NEW_SOURCE && (
        <Stack gap="cozy">
          <FormField
            label="Source name"
            id="wizard-source-name"
            hint="How this origin appears in the sources list, e.g. prod-alertmanager."
            required
          >
            <Input
              id="wizard-source-name"
              value={state.newSourceName}
              onChange={(e) => patch({ newSourceName: e.target.value })}
              placeholder="prod-alertmanager"
              maxLength={128}
            />
          </FormField>
          <Stack gap="snug">
            <SectionLabel>Provider</SectionLabel>
            <RadioGroup value={providerCard} onValueChange={chooseProvider} aria-label="Provider">
              <Stack gap="cozy">
                {groupByCategory(providerCards).map(({ title, items }) => (
                  <Stack key={title ?? 'all'} gap="snug">
                    {title !== undefined && (
                      <Text size="caption" color="subtle">
                        {title}
                      </Text>
                    )}
                    <Grid cols={{ base: 1, sm: 2 }} gap="cozy">
                      {items.map((p) => (
                        <RadioCard
                          key={p.value}
                          value={p.value}
                          selected={providerCard === p.value}
                          onSelect={chooseProvider}
                          icon={p.icon}
                          title={p.name}
                          description={p.description}
                        />
                      ))}
                    </Grid>
                  </Stack>
                ))}
              </Stack>
            </RadioGroup>
            {templatesFailed && (
              <Text size="caption" color="subtle">
                The tools with a setup of their own could not be loaded. Any tool can still be
                connected by hand.
              </Text>
            )}
            {state.newSourceTemplate !== null && state.newSourceTemplate.triggers.length > 1 && (
              <Stack gap="snug">
                <SectionLabel>Start from</SectionLabel>
                <RadioGroup
                  value={state.newSourceTemplateTrigger}
                  onValueChange={chooseStart}
                  aria-label="Start from"
                >
                  <Grid cols={{ base: 1, sm: 2 }} gap="cozy">
                    {state.newSourceTemplate.triggers.map((t) => (
                      <RadioCard
                        key={t.name}
                        value={t.name}
                        selected={state.newSourceTemplateTrigger === t.name}
                        onSelect={chooseStart}
                        title={t.name}
                      />
                    ))}
                  </Grid>
                </RadioGroup>
              </Stack>
            )}
            {state.newSourceTemplate !== null && (
              <Text size="caption" color="subtle">
                Once the trigger is created, you see what to paste into{' '}
                {state.newSourceTemplate.name}, with the address filled in.
              </Text>
            )}
          </Stack>
          {setUpByHand(state) && (
            <GenericSourceSetup
              alert={state.newSourceProvider === ALERT_PROVIDER}
              draft={state.newSourceGeneric}
              onChange={(next) =>
                patch({
                  newSourceGeneric: next,
                  ...(state.newSourceProvider === GENERIC_PROVIDER &&
                    next.eventLocation !== state.newSourceGeneric.eventLocation && {
                      eventType: defaultEventType(next.eventLocation),
                    }),
                })
              }
              secret={state.newSourceSecret}
              onSecretChange={(newSourceSecret) => patch({ newSourceSecret })}
            />
          )}
        </Stack>
      )}

      <EventFiltersSection
        title="Event filters"
        category={category}
        catalog={catalog}
        eventType={state.eventType}
        filters={state.filters}
        schemaless={schemaless}
        eventHelp={
          category === 'chat'
            ? 'The message that starts a run. Messages from bots and apps never do.'
            : schemaless
              ? 'The event type this trigger listens for, as the sender names it. Types this source has received are suggested.'
              : "The event type this trigger listens for, from the provider's published schema."
        }
        filtersHelp={copy.filtersHelp}
        onEventTypeChange={(eventType) => {
          // Picking the chosen event again keeps its loaded fields and the filters.
          if (eventType === state.eventType) return;
          if (category === 'chat') {
            patch({ eventType, eventFields: null, eventFieldsFailed: false, filters: [] });
          } else {
            // Typing keeps the filters: a schemaless source's fields do not depend on the event.
            patch(schemaless ? { eventType } : { eventType, filters: [] });
          }
        }}
        onFiltersChange={(filters) => patch({ filters })}
      />

      <SenderRestrictionEditor
        identifiesSenders={catalog.identifiesSenders}
        roles={catalog.roles}
        value={state.senders}
        onChange={(senders) => patch({ senders })}
        idPlaceholder={SENDER_ID_EXAMPLE[category]}
      />

      {category === 'webhook' && context.routing !== undefined && (
        <MessageSwitch
          checked={state.sendsMessage}
          onChange={(sendsMessage) => patch({ sendsMessage })}
        />
      )}

      <PromptField
        message={state.sendsMessage}
        value={state.promptTemplate}
        onChange={(next) => patch({ promptTemplate: next })}
        hint="What the run starts with. Delivery values follow it in a block marked as untrusted data."
        catalog={fields}
        openCatalog={schemaless}
        catalogLabel={
          schemaless
            ? 'Delivery metadata. Type any payload path, such as {{ data.issue.title }}.'
            : state.eventType
              ? `Fields on ${eventName} ${copy.arrivals}.`
              : 'Choose an event to see its fields.'
        }
        placeholder={
          alertSource
            ? ALERT_PROMPT_PLACEHOLDER
            : schemaless
              ? GENERIC_PROMPT_PLACEHOLDER
              : copy.promptPlaceholder
        }
      />
      {!state.sendsMessage && <DataBlockPreview template={state.promptTemplate} />}
    </Stack>
  );
}

function validateSource(category: ListeningCategory) {
  return (state: WizardState) =>
    validateNamedPromptStep(state, (s) => {
      if (s.sourceChoice === NEW_SOURCE) {
        if (!s.newSourceName.trim())
          return { valid: false, hint: 'Name the source you are creating.' };
        if (!s.newSourceProvider) return { valid: false, hint: 'Choose a provider.' };
        if (setUpByHand(s)) {
          const hint = genericDraftHint(setupDraftOf(s), s.newSourceSecret);
          if (hint !== undefined) return { valid: false, hint };
        }
      } else if (!s.sourceChoice) {
        return { valid: false, hint: `Choose where ${COPY[category].arrivals} come from.` };
      }
      if (!s.eventType.trim())
        return {
          valid: false,
          hint:
            category === 'chat'
              ? 'Choose the message this trigger listens for.'
              : 'Choose the event this trigger listens for.',
        };
      const filters = validateFilters(s.filters);
      if (!filters.valid || category !== 'chat') return filters;
      return validateChatFields(s);
    });
}

/**
 * Every field a chat trigger names on its source step: prompt placeholders
 * and filter fields. The backend refuses anything else at create.
 */
function validateChatFields(s: WizardState) {
  if (s.eventFields === null)
    return {
      valid: false,
      hint: s.eventFieldsFailed
        ? 'Could not load the message fields. Close the wizard and open it again to retry.'
        : 'Loading the message fields…',
    };
  const keys = [
    ...placeholderKeys(s.promptTemplate),
    ...s.filters.map((row) => row.field.trim()).filter(Boolean),
  ];
  const unknown = firstUnknownChatField(keys, s.eventFields);
  return unknown === undefined ? VALID : { valid: false, hint: unknownFieldHint(unknown) };
}

/** The Integration that owns the chosen source, if one does. */
function owningIntegration(state: WizardState, context: WizardContext) {
  if (state.sourceChoice === NEW_SOURCE) return undefined;
  const source = context.sources.find((s) => s.id === state.sourceChoice);
  return source?.integration ? { name: source.integration, provider: source.provider } : undefined;
}

/** The done block of a trigger on an Integration's source: there is nothing to set up. */
function IntegrationDone({
  name,
  provider,
  chat,
}: {
  name: string;
  provider: string;
  chat: boolean;
}) {
  const displayName = useIntegrationSummaries().get(name)?.displayName;
  return (
    <Stack
      gap="snug"
      minWidth={{ base: 'full', sm: 'prose' }}
      maxWidth={{ base: 'full', sm: 'prose' }}
      align="center"
    >
      <IntegrationNote integration={name} provider={provider} displayName={displayName} />
      {chat && (
        <Text size="caption" color="subtle" align="center">
          Invite the bot to the channels this trigger should hear.
        </Text>
      )}
    </Stack>
  );
}

/** The chat command kind's done block: the request URL the chat app sends events to. */
function ChatDoneContent({ state, context, endpoint }: DoneContentProps) {
  const owner = owningIntegration(state, context);
  if (owner) return <IntegrationDone name={owner.name} provider={owner.provider} chat />;
  if (!endpoint) return null;
  const provider = catalogProvider(state, context.sources);
  const note = `Set this request URL in your ${providerName(provider)} app’s event settings.`;
  return (
    <Stack
      gap="snug"
      minWidth={{ base: 'full', sm: 'prose' }}
      maxWidth={{ base: 'full', sm: 'prose' }}
    >
      <FieldRow
        leading={
          <Text as="span" size="caption" mono color="subtle">
            request URL
          </Text>
        }
        actions={<CopyButton value={endpoint} label="Copy request URL" />}
      >
        <Text as="span" size="caption" mono truncate>
          {endpoint}
        </Text>
      </FieldRow>
      <Text size="caption" color="subtle" align="center">
        {note}
      </Text>
    </Stack>
  );
}

function WebhookDoneContent({ state, context, sourceId, endpoint, secret }: DoneContentProps) {
  const owner = owningIntegration(state, context);
  if (owner) return <IntegrationDone name={owner.name} provider={owner.provider} chat={false} />;
  if (!endpoint) return null;
  const created = state.sourceChoice === NEW_SOURCE;
  const template = created ? state.newSourceTemplate : null;
  if (template !== null && secret && sourceId)
    return (
      <Stack
        gap="comfortable"
        minWidth={{ base: 'full', md: 'document' }}
        maxWidth={{ base: 'full', md: 'document' }}
      >
        <TemplateSetup template={template} sourceId={sourceId} address={endpoint} secret={secret} />
        <FirstDelivery sourceId={sourceId} sender={template.name} />
      </Stack>
    );
  const pasted = created && setUpByHand(state) && pastesSecret(state.newSourceGeneric);
  const existing = context.sources.find((s) => s.id === state.sourceChoice);
  const trust = !created
    ? existing && googleTrustOf(existing.provider, existing.config)
    : setUpByHand(state)
      ? googleTrustOf(state.newSourceProvider, genericConfigFrom(setupDraftOf(state)))
      : undefined;
  return (
    <Stack
      gap="snug"
      minWidth={{ base: 'full', sm: 'prose' }}
      maxWidth={{ base: 'full', sm: 'prose' }}
    >
      <FieldRow
        leading={<Icon name="lock" size="2xs" color="muted" label="" />}
        actions={<CopyButton value={endpoint} label="Copy webhook URL" />}
      >
        <Text as="span" size="caption" mono truncate>
          {endpoint}
        </Text>
      </FieldRow>
      <FieldRow
        leading={
          <Text as="span" size="caption" mono color="subtle">
            content type
          </Text>
        }
        actions={<CopyButton value="application/json" label="Copy content type" />}
      >
        <Text as="span" size="caption" mono color="muted" truncate>
          application/json
        </Text>
      </FieldRow>
      {trust ? (
        <>
          {[
            { label: 'audience', value: trust.audience },
            { label: 'service account', value: trust.serviceAccount },
          ].map(({ label, value }) => (
            <FieldRow
              key={label}
              leading={
                <Text as="span" size="caption" mono color="subtle">
                  {label}
                </Text>
              }
              actions={<CopyButton value={value} label={`Copy ${label}`} />}
            >
              <Text as="span" size="caption" mono color="muted" truncate>
                {value}
              </Text>
            </FieldRow>
          ))}
          <Text size="caption" color="subtle" align="center">
            Have your sender post to this address with a Google ID token of this service account,
            made for this audience.
          </Text>
        </>
      ) : secret ? (
        <>
          <FieldRow
            leading={
              <Text as="span" size="caption" mono color="subtle">
                secret
              </Text>
            }
            actions={<CopyButton value={secret} label="Copy signing secret" />}
          >
            <Text as="span" size="caption" mono color="muted" truncate>
              {secret}
            </Text>
          </FieldRow>
          <Text size="caption" color="subtle" align="center">
            Add this URL, content type and secret to your provider&apos;s webhook settings. The
            secret is shown once.
          </Text>
        </>
      ) : (
        <Text size="caption" color="subtle" align="center">
          {pasted
            ? 'Add this URL and content type to your sender’s webhook settings. Deliveries are verified with the secret you pasted.'
            : `Add this URL and content type to your provider’s webhook settings on ${context.ingestHost}. The signing secret was shown when the source was created.`}
        </Text>
      )}
      {created && sourceId && (
        <FirstDelivery sourceId={sourceId} sender={state.newSourceName.trim()} />
      )}
    </Stack>
  );
}

/** The source step, review rows and draft both kinds share; they differ in their category. */
function sourceKind(
  category: ListeningCategory,
): Pick<
  TriggerKindDefinition,
  'apiKind' | 'sourceCategory' | 'steps' | 'summarize' | 'draftPatch'
> {
  return {
    apiKind: 'webhook',
    sourceCategory: category,
    steps: [
      {
        id: 'source',
        title: 'Source',
        description: (productName) =>
          category === 'chat'
            ? `Choose the chat app that sends messages to ${productName}, which message starts a run, and what the agent is asked to do.`
            : `Choose the source that posts to ${productName}, which of its events starts a run, and what the agent is asked to do.`,
        Component: StepSource,
        validate: validateSource(category),
      },
    ],
    summarize: (state, context) => {
      const source = context.sources.find((s) => s.id === state.sourceChoice);
      const rows = [
        {
          key: 'Source',
          value:
            state.sourceChoice === NEW_SOURCE
              ? `${state.newSourceName || '—'} (new, ${state.newSourceTemplate?.name ?? providerName(state.newSourceProvider)})`
              : (source?.name ?? '—'),
        },
        category === 'chat'
          ? { key: 'Event', value: chatEventLabel(state.eventType) }
          : { key: 'Event', value: state.eventType, mono: true },
      ];
      if (state.sourceChoice === NEW_SOURCE && setUpByHand(state)) {
        const generic = state.newSourceGeneric;
        const method = VERIFICATION_METHODS.find((m) => m.value === generic.method);
        const secretFrom = pastesSecret(generic) ? 'pasted secret' : 'generated secret';
        rows.push({
          key: 'Verification',
          value:
            generic.method === 'google_id_token'
              ? (method?.title ?? '')
              : `${method?.title ?? ''}, ${secretFrom}`,
        });
        // The sender names each event: say where the id is read from, so a
        // reader of the review can tell a repeat from a second run.
        if (generic.eventIdLocation !== 'none')
          rows.push({
            key: 'Event id',
            value: `${generic.eventIdLocation === 'header' ? 'header' : 'field'} ${generic.eventIdKey.trim() || '—'}`,
            mono: true,
          });
      }
      const filters = describeMatchCondition(state.filters);
      if (filters) rows.push({ key: 'Filters', value: filters, mono: true });
      const senders = [...splitIds(state.senders.ids), ...state.senders.roles];
      if (senders.length > 0) rows.push({ key: 'Senders', value: senders.join(', '), mono: true });
      return rows;
    },
    draftPatch: (state, sources = []) => {
      // The match condition is webhook-only, so it is folded here beside the
      // source and event it belongs to rather than in the shared draft builder.
      const matchCondition = matchConditionFrom(state.filters);
      const matchContains = matchContainsFrom(state.filters);
      const senderRestriction = senderRestrictionFrom(state.senders);
      // Both only work with `wait`, so a leftover value is dropped otherwise.
      const waits = state.overflow === 'wait';
      const alertOver = waits ? alertOverOf(state, sources) : '';
      const coalesce = waits
        ? coalesceFrom(savedCoalesce({ coalesce: coalesceDraftOf(state), alertOver }))
        : undefined;
      return {
        source:
          state.sourceChoice !== NEW_SOURCE
            ? { existingId: state.sourceChoice }
            : {
                newName: state.newSourceName.trim(),
                provider: state.newSourceProvider,
                ...(state.newSourceTemplate?.source.config !== undefined && {
                  config: state.newSourceTemplate.source.config,
                }),
                ...(setUpByHand(state) && {
                  config: genericConfigFrom(setupDraftOf(state)),
                  ...(pastesSecret(state.newSourceGeneric) && {
                    signingSecret: state.newSourceSecret.trim(),
                  }),
                }),
              },
        eventType: state.eventType.trim(),
        ...(matchCondition ? { matchCondition } : {}),
        ...(matchContains ? { matchContains } : {}),
        ...(senderRestriction ? { senderRestriction } : {}),
        ...(coalesce ? { coalesce } : {}),
        ...(alertOver ? { alertOver } : {}),
      };
    },
  };
}

export const webhookKind: TriggerKindDefinition = {
  id: 'webhook',
  icon: 'webhook',
  title: 'Webhook',
  description: (productName) =>
    `An external service posts a signed event to your ${productName} endpoint.`,
  example: 'GitHub, Alertmanager, any signed webhook',
  ...sourceKind('webhook'),
  doneContent: WebhookDoneContent,
};

/**
 * A chat command trigger is stored as a webhook trigger on a chat source, so
 * this entry reuses the webhook module and lists only chat sources.
 */
export const chatKind: TriggerKindDefinition = {
  id: 'chat',
  icon: 'send',
  title: 'Chat command',
  description: 'Someone mentions the bot in a channel or sends it a direct message.',
  example: 'Slack',
  ...sourceKind('chat'),
  doneContent: ChatDoneContent,
  coalesceKeyExample: chatConversationKey,
};
