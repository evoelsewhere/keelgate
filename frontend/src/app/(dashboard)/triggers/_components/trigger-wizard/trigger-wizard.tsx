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
  type StepValidation,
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

/** A source that an earlier try made, with the settings it was asked for. */
interface MadeSource {
  source: CreatedSource;
  asked: string;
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
  // The sources of earlier tries whose trigger failed.
  const [made, setMade] = useState<MadeSource[]>([]);

  const routing = useRoutingOptions(allowRouting && kind !== null, factoryId);
  // A retry must not reuse a source that is gone.
  const forget = useCallback(
    (id: string | undefined) => setMade((all) => all.filter((m) => m.source.id !== id)),
    [],
  );
  const removal = useMemo<SourceRemoval | undefined>(
    () =>
      sourceRemoval && {
        triggersOn: sourceRemoval.triggersOn,
        remove: async (id) => {
          const failure = await sourceRemoval.remove(id);
          if (failure === null) forget(id);
          return failure;
        },
      },
    [sourceRemoval, forget],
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
  const isLast = steps.length > 0 && step === steps.length - 1;
  const checks = state === null ? [] : steps.map((s) => s.validate(state, context));
  const firstInvalid = checks.findIndex((check) => !check.valid);
  // The last step creates the trigger, so it waits for every step and names the one at fault.
  const validation: StepValidation =
    isLast && firstInvalid !== -1
      ? {
          valid: false,
          hint: `${steps[firstInvalid]?.title}: ${checks[firstInvalid]?.hint ?? 'This step is not complete.'}`,
        }
      : (checks[step] ?? { valid: false });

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
      withMadeSource(
        { ...draft, ...(factoryId && draft.targetKind === 'message' && { factoryId }) },
        made,
      ),
    );
    setPending(false);
    if (!result.ok) {
      setError(result.error);
      forget(result.removedSource);
      const source = result.createdSource;
      if (source) setMade((all) => [...all, { source, asked: JSON.stringify(draft.source) }]);
      return;
    }
    setCreated({
      triggerId: result.triggerId,
      sourceId: result.sourceId,
      endpoint: result.endpoint,
      // A secret is only ever shown beside the address of its own source.
      secret: result.secret ?? made.find((m) => m.source.id === result.sourceId)?.source.secret,
      signingKey: result.signingKey,
    });
    forget(result.sourceId);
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
    made,
    forget,
  ]);

  // Closing throws away what differs from how the chosen kind starts.
  const dirty =
    !pending &&
    !created &&
    state !== null &&
    started !== null &&
    entered(state) !== entered(started);

  const StepBody = currentStep?.Component;
  const hasKind = definition !== null && state !== null;

  return (
    <Wizard
      open
      // A create that is under way cannot be taken back, and its secret is shown once.
      onClose={pending ? () => undefined : onClose}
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
            // No mark leads past a step that is not valid.
            maxVisited={firstInvalid === -1 ? maxVisited : Math.min(maxVisited, firstInvalid)}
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
 * What a retry does about a source that an earlier try made under the same name:
 * it takes that one while the settings are the same, and replaces it otherwise.
 */
function withMadeSource(draft: TriggerDraft, made: readonly MadeSource[]): TriggerDraft {
  const source = draft.source;
  if (source === undefined || !('newName' in source)) return draft;
  const mine = made.find((m) => m.source.name === source.newName);
  if (mine === undefined) return draft;
  return {
    ...draft,
    source:
      mine.asked === JSON.stringify(source)
        ? { existingId: mine.source.id }
        : { ...source, replaces: mine.source.id },
  };
}
