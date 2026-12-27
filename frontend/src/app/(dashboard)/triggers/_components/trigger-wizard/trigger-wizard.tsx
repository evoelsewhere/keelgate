'use client';

/** @tier 3 — triggers-scoped. The New Trigger flow: kind picker, then the
 * chosen kind's steps, then the success screen, all in one builder modal.
 * Everything kind-specific comes from the registry in ./kinds. */

import { useCallback, useMemo, useState } from 'react';
import { Heading, Stack, Text, Wizard } from '@keelgate/hades';
import { useBrand } from '@keelgate/theme/brand-provider';
import { KindPicker } from './kind-picker';
import { SuccessPanel } from './success-panel';
import { SHARED_STEPS } from './shared-steps';
import { TRIGGER_KINDS } from './kinds';
import { initialState, stepsFor, toDraft } from './wizard-state';
import { useRoutingOptions } from './use-routing-options';
import {
  brandedCopy,
  type ConsoleKind,
  type CreatedSource,
  type SourceRemoval,
  type TriggerDraft,
  type TriggerWizardProps,
  type TriggerWizardSource,
  NEW_SOURCE,
  type WizardContext,
  type WizardState,
} from './types';

interface Created {
  triggerId: string;
  sourceId?: string;
  endpoint?: string;
  secret?: string;
  signingKey?: string;
}

/** What the person entered: the fields an event has are read from the server, not typed. */
const entered = (state: WizardState) =>
  JSON.stringify({ ...state, eventFields: null, eventFieldsFailed: false });

/** How the steps of a kind start. Without a source, a person who may add none has chosen nothing. */
function startOf(
  kind: ConsoleKind,
  sources: readonly TriggerWizardSource[],
  allowNewSource: boolean,
): WizardState {
  const state = initialState(TRIGGER_KINDS[kind], sources);
  return allowNewSource || state.sourceChoice !== NEW_SOURCE
    ? state
    : { ...state, sourceChoice: '' };
}

export function TriggerWizard({
  initialKind,
  agents,
  agentsError = null,
  sources,
  ingestHost,
  allowRouting = false,
  factoryId,
  allowNewSource = true,
  onCreate,
  sourceRemoval,
  onClose,
}: TriggerWizardProps) {
  const { productName } = useBrand();
  const [kind, setKind] = useState<ConsoleKind | null>(initialKind ?? null);
  const [state, setState] = useState<WizardState | null>(() =>
    initialKind ? startOf(initialKind, sources, allowNewSource) : null,
  );
  // The state the chosen kind started from. Its blank field has a random id, so it is kept, not remade.
  const [started, setStarted] = useState(state);
  const [step, setStep] = useState(0);
  const [maxVisited, setMaxVisited] = useState(0);
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [created, setCreated] = useState<Created | null>(null);
  const [createdSource, setCreatedSource] = useState<CreatedSource | null>(null);

  const routing = useRoutingOptions(allowRouting && kind !== null, factoryId);
  // A retry must not reuse a source that was deleted after the failed attempt created it.
  const removal = useMemo<SourceRemoval | undefined>(
    () =>
      sourceRemoval && {
        triggersOn: sourceRemoval.triggersOn,
        remove: async (id) => {
          const failure = await sourceRemoval.remove(id);
          if (failure === null) setCreatedSource((made) => (made?.id === id ? null : made));
          return failure;
        },
      },
    [sourceRemoval],
  );
  const context = useMemo<WizardContext>(
    () => ({
      agents,
      agentsError,
      sources,
      ingestHost,
      allowNewSource,
      ...(routing !== undefined && { routing }),
      ...(removal !== undefined && { sourceRemoval: removal }),
    }),
    [agents, agentsError, sources, ingestHost, allowNewSource, routing, removal],
  );

  const definition = kind ? TRIGGER_KINDS[kind] : null;
  const steps = useMemo(() => (definition ? stepsFor(definition, SHARED_STEPS) : []), [definition]);

  const wizardSteps = useMemo(() => steps.map((s) => ({ id: s.id, title: s.title })), [steps]);

  const patch = useCallback(
    (next: Partial<WizardState>) => setState((prev) => (prev ? { ...prev, ...next } : prev)),
    [],
  );

  const chooseKind = useCallback(
    (next: ConsoleKind) => {
      setKind(next);
      const start = startOf(next, sources, allowNewSource);
      setState(start);
      setStarted(start);
      setStep(0);
      setMaxVisited(0);
      setError(null);
      setCreated(null);
    },
    [sources, allowNewSource],
  );

  const backToPicker = useCallback(() => {
    setKind(null);
    setState(null);
    setStep(0);
    setMaxVisited(0);
    setError(null);
    setCreated(null);
  }, []);

  const handleBack = useCallback(() => {
    if (step === 0) {
      backToPicker();
      return;
    }
    setStep((s) => s - 1);
  }, [step, backToPicker]);

  const currentStep = steps[step];
  const validation =
    definition && state && currentStep ? currentStep.validate(state, context) : { valid: false };
  const isLast = steps.length > 0 && step === steps.length - 1;

  const handleNext = useCallback(async () => {
    if (!definition || !state || !validation.valid || pending) return;
    if (!isLast) {
      const next = step + 1;
      setStep(next);
      setMaxVisited((m) => Math.max(m, next));
      return;
    }
    setPending(true);
    setError(null);
    const draft = toDraft(definition, state, sources);
    const result = await onCreate(
      reuseCreatedSource(
        { ...draft, ...(factoryId && draft.targetKind === 'message' && { factoryId }) },
        createdSource,
      ),
    );
    setPending(false);
    if (!result.ok) {
      setError(result.error);
      if (result.createdSource) setCreatedSource(result.createdSource);
      return;
    }
    setCreated({
      triggerId: result.triggerId,
      sourceId: result.sourceId,
      endpoint: result.endpoint,
      secret: result.secret ?? createdSource?.secret,
      signingKey: result.signingKey,
    });
  }, [
    definition,
    state,
    validation.valid,
    pending,
    isLast,
    step,
    sources,
    factoryId,
    onCreate,
    createdSource,
  ]);

  // Closing throws away what differs from how the chosen kind starts.
  const dirty =
    !created && state !== null && started !== null && entered(state) !== entered(started);

  const StepBody = currentStep?.Component;
  const hasKind = definition !== null && state !== null;

  return (
    <Wizard
      open
      onClose={onClose}
      dirty={dirty}
      icon={definition?.icon ?? 'zap'}
      title="New trigger"
      subtitle={definition ? definition.id : undefined}
      hint={validation.hint}
      hintVariant={validation.valid ? 'warning' : 'error'}
      steps={
        hasKind && !created ? (
          <Wizard.Steps
            label="New trigger"
            steps={wizardSteps}
            current={step}
            maxVisited={maxVisited}
            onGoTo={(i) => {
              setStep(i);
              setError(null);
            }}
          />
        ) : undefined
      }
      footer={
        hasKind && !created ? (
          <Wizard.Footer
            onBack={handleBack}
            onNext={() => void handleNext()}
            nextDisabled={!validation.valid}
            onSubmit={isLast ? () => void handleNext() : undefined}
            submitLabel="Create trigger"
            pending={pending}
            pendingLabel="Creating…"
          />
        ) : undefined
      }
    >
      {created && definition && state ? (
        <Wizard.Step fullPage>
          <SuccessPanel
            definition={definition}
            state={state}
            context={context}
            triggerId={created.triggerId}
            sourceId={created.sourceId}
            endpoint={created.endpoint}
            secret={created.secret}
            signingKey={created.signingKey}
            onClose={onClose}
            onCreateAnother={backToPicker}
          />
        </Wizard.Step>
      ) : !hasKind ? (
        /* ── Phase one: choose what starts the run ─────────────────────────── */
        <Wizard.Step fullPage>
          <Stack grow overflowY="auto" align="center">
            <Stack
              minWidth={{ lg: 'document' }}
              maxWidth={{ lg: 'document' }}
              padding="relaxed"
              gap="relaxed"
            >
              <Stack gap="snug">
                <Heading variant="subsection">New trigger</Heading>
                <Text size="supporting" color="muted">
                  Choose what starts it. Every trigger names one target and is policy-checked before
                  it fires.
                </Text>
              </Stack>
              <KindPicker onSelect={chooseKind} />
            </Stack>
          </Stack>
        </Wizard.Step>
      ) : (
        <Wizard.Step>
          <Stack gap="snug">
            <Heading variant="subsection">{currentStep?.title}</Heading>
            <Text size="supporting" color="muted">
              {currentStep && brandedCopy(currentStep.description, productName)}
            </Text>
          </Stack>
          {StepBody && (
            <StepBody
              state={state}
              patch={patch}
              context={context}
              definition={definition}
              error={error}
              onGoTo={(stepId) => {
                const target = steps.findIndex((s) => s.id === stepId);
                if (target >= 0 && target <= maxVisited) setStep(target);
              }}
            />
          )}
        </Wizard.Step>
      )}
    </Wizard>
  );
}

/**
 * Points a retry at the source an earlier attempt created, while the draft
 * still asks for that same new source.
 */
function reuseCreatedSource(draft: TriggerDraft, made: CreatedSource | null): TriggerDraft {
  const source = draft.source;
  if (made === null || source === undefined || !('newName' in source)) return draft;
  if (source.newName !== made.name || source.provider !== made.provider) return draft;
  return { ...draft, source: { existingId: made.id } };
}
