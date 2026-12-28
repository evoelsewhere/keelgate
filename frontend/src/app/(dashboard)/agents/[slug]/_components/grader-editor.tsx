'use client';

/**
 * @tier 3 · agents/[slug]-scoped. Creates a Grader or changes a console one. A refused save keeps
 * what was typed and puts each problem at its question and field.
 */

import { useCallback, useEffect, useId, useState } from 'react';
import NextLink from 'next/link';
import {
  Alert,
  Anchor,
  Button,
  Callout,
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
  ConfirmDialog,
  Form,
  FormField,
  Icon,
  Input,
  Modal,
  ModalBody,
  ModalColumns,
  ModalFooter,
  ModalHeader,
  NativeSelect,
  Separator,
  Stack,
  Text,
  Textarea,
} from '@keelgate/hades';
import { useIsDesktop } from '@keelgate/components';
import { APP_ROUTES } from '@keelgate/lib/routing/routes';
import { slugInput } from '@keelgate/lib/slug';
import type { GraderDetail, GraderModel, GraderProblem } from '@keelgate/shared/api';
import { fetchAgentGrader } from '../_services/agent-detail-api';
import {
  addGrader,
  changeGrader,
  graderFailure,
  graderProblems,
  readGraderModels,
} from '../_services/grader-write-api';
import {
  bodyOf,
  DEFAULT_BAND,
  draftOf,
  makesNewVersion,
  newGrader,
  newQuestion,
  numberProblems,
  type GraderDraft,
} from '../_lib/grader-form';
import { BandFields, GraderQuestionFields } from './grader-question';

const MAX_QUESTIONS = 32;

/** The groups of the model choice, in the order they are offered. */
const MODEL_KINDS = [
  { kind: 'decision', label: 'Decision models' },
  { kind: 'chat', label: 'Chat models, which state their own confidence' },
] as const satisfies { kind: GraderModel['kind']; label: string }[];

type Models = { list: GraderModel[] } | { error: string } | null;

/** The models the caller can name, read when the editor opens. */
function useGraderModels(agentTypeId: string): [Models, () => void] {
  const [models, setModels] = useState<Models>(null);
  const [attempt, setAttempt] = useState(0);
  useEffect(() => {
    let current = true;
    void readGraderModels(agentTypeId).then((res) => {
      if (current) setModels(res.ok ? { list: res.data.models } : { error: res.message });
    });
    return () => {
      current = false;
    };
  }, [agentTypeId, attempt]);
  const retry = useCallback(() => {
    setModels(null);
    setAttempt((n) => n + 1);
  }, []);
  return [models, retry];
}

function ModelField({
  models,
  value,
  onChange,
  onRetry,
  error,
}: {
  models: Models;
  value: string;
  onChange: (model: string) => void;
  onRetry: () => void;
  error?: string;
}) {
  if (models && 'error' in models)
    return (
      <Alert variant="error">
        <Stack gap="snug" align="start">
          {models.error}
          <Button type="button" variant="outline" size="sm" onClick={onRetry}>
            Try again
          </Button>
        </Stack>
      </Alert>
    );
  const list = models?.list ?? [];
  if (models && list.length === 0 && !value)
    return (
      <Callout variant="warning">
        <Stack gap="tight">
          <Text size="supporting">No model can grade yet.</Text>
          <Text size="caption" color="muted">
            Add a provider that offers a decision model or a chat model in the{' '}
            <Anchor asChild size="sm">
              <NextLink href={`${APP_ROUTES.modelGateway.catalog}?tab=providers`}>
                model catalog
              </NextLink>
            </Anchor>
            , or ask an administrator to let you use one.
          </Text>
        </Stack>
      </Callout>
    );
  // The model a saved Grader asks stays selectable when it is not in the caller's list.
  const kept = value && !list.some((m) => m.model === value);
  const chat = list.some((m) => m.model === value && m.kind === 'chat');
  return (
    <FormField
      label="Model"
      hint={
        "It answers the questions for every run, which is paid from the organization's budget." +
        (chat
          ? ' This is a chat model: it states its own confidence as high, medium or low, and a low one counts as uncertain.'
          : '')
      }
      {...(error && { error })}
    >
      <NativeSelect value={value} onChange={(e) => onChange(e.target.value)}>
        <option value="">{models ? 'Choose a model' : 'Loading models…'}</option>
        {kept && <option value={value}>{value}</option>}
        {MODEL_KINDS.map(({ kind, label }) => {
          const models = list.filter((m) => m.kind === kind);
          return (
            models.length > 0 && (
              <optgroup key={kind} label={label}>
                {models.map((m) => (
                  <option key={m.model} value={m.model}>
                    {m.display_name || m.model}
                  </option>
                ))}
              </optgroup>
            )
          );
        })}
      </NativeSelect>
    </FormField>
  );
}

export function GraderEditor({
  agentTypeId,
  grader,
  onClose,
  onSaved,
}: {
  agentTypeId: string;
  /** The Grader to change; absent to create one. */
  grader?: GraderDetail;
  onClose: () => void;
  onSaved: (name: string) => void;
}) {
  const size = useIsDesktop() ? 'sm' : 'lg';
  const formId = useId();
  const [models, retryModels] = useGraderModels(agentTypeId);
  // What is saved, which says whether a save makes a new version, and the revision it has.
  const [saved, setSaved] = useState(() =>
    grader ? { draft: draftOf(grader), revision: grader.revision ?? 0 } : null,
  );
  const [draft, setDraft] = useState<GraderDraft>(() => saved?.draft ?? newGrader());
  const [advanced, setAdvanced] = useState(() => Boolean(draft.appliesWhen || draft.band));
  const [problems, setProblems] = useState<GraderProblem[]>([]);
  const [failure, setFailure] = useState<string | null>(null);
  const [stale, setStale] = useState(false);
  const [busy, setBusy] = useState(false);

  const set = (patch: Partial<GraderDraft>) => setDraft((d) => ({ ...d, ...patch }));
  // Closing throws away what differs from what is saved, or from the blank form.
  const [blank] = useState(draft);
  const [confirmingDiscard, setConfirmingDiscard] = useState(false);
  const requestClose = () => {
    if (JSON.stringify(draft) === JSON.stringify(saved?.draft ?? blank)) onClose();
    else setConfirmingDiscard(true);
  };
  const newVersion = saved !== null && makesNewVersion(saved.draft, draft);

  async function load() {
    if (!grader) return;
    setBusy(true);
    const res = await fetchAgentGrader(agentTypeId, grader.name);
    setBusy(false);
    if (!res.data) return setFailure(res.error ?? 'The Grader could not be read.');
    const next = { draft: draftOf(res.data), revision: res.data.revision ?? 0 };
    setSaved(next);
    setDraft(next.draft);
    setProblems([]);
    setFailure(null);
    setStale(false);
  }

  async function save() {
    if (busy) return;
    setFailure(null);
    setStale(false);
    const local = numberProblems(draft);
    setProblems(local);
    if (local.length) return;
    setBusy(true);
    const body = bodyOf(draft);
    const res = grader
      ? await changeGrader(agentTypeId, grader.name, { ...body, revision: saved?.revision ?? 0 })
      : await addGrader(agentTypeId, body);
    setBusy(false);
    if (res.ok) return onSaved(body.name ?? '');
    const found = graderProblems(res);
    setProblems(found);
    setStale(grader !== undefined && res.code === 'conflict');
    // A Grader that is not saved yet has no one else's change to speak of.
    if (!found.length) setFailure(grader ? graderFailure(res) : res.message);
  }

  const own = problems.filter((p) => p.question === null);
  const at = (field: string) => {
    const message = own.find((p) => p.field === field)?.message;
    return message ? { error: message } : {};
  };
  const shownFields = ['description', 'model', 'min_pass_rate', ...(grader ? [] : ['name'])];
  if (advanced) shownFields.push('applies_when', ...(draft.band ? ['threshold'] : []));
  const rest = own.filter((p) => !shownFields.includes(p.field));
  const title = grader ? 'Edit Grader' : 'New Grader';

  const description = (
    <FormField label="What it checks" hint="One line, shown as its title." {...at('description')}>
      <Input value={draft.description} onChange={(e) => set({ description: e.target.value })} />
    </FormField>
  );

  return (
    <Modal
      open
      onClose={busy ? () => undefined : requestClose}
      size="wide"
      dismissOnOutsideClick={false}
    >
      <ModalHeader title={title} {...(grader && { description: grader.name })} />
      <ModalBody>
        <Form
          id={formId}
          aria-label={title}
          gap="comfortable"
          noValidate
          onSubmit={(e) => {
            e.preventDefault();
            void save();
          }}
        >
          {grader ? (
            description
          ) : (
            <ModalColumns>
              {description}
              <FormField
                label="Name"
                hint="Lower case. It cannot be changed later."
                {...at('name')}
              >
                <Input
                  mono
                  value={draft.name}
                  placeholder="tests-run"
                  onChange={(e) => set({ name: slugInput(e.target.value) })}
                />
              </FormField>
            </ModalColumns>
          )}
          <ModalColumns>
            <ModelField
              models={models}
              value={draft.model}
              onChange={(model) => set({ model })}
              onRetry={retryModels}
              {...at('model')}
            />
            <FormField
              label="Minimum pass rate (%)"
              hint="Optional. The Grader shows as failing when fewer of its last 30 graded runs pass."
              {...at('min_pass_rate')}
            >
              <Input
                inputMode="numeric"
                value={draft.minPassRate}
                onChange={(e) => set({ minPassRate: e.target.value })}
              />
            </FormField>
          </ModalColumns>

          <Separator />
          <Text size="caption" color="muted">
            A run passes when every question that applies to it passes. One failed question fails
            the run, and an unsure answer leaves it uncertain.
          </Text>
          {draft.questions.map((question, index) => (
            <Stack key={question.key} gap="comfortable">
              <GraderQuestionFields
                question={question}
                number={index + 1}
                problems={problems.filter((p) => p.question === index)}
                onChange={(next) => {
                  set({
                    questions: draft.questions.map((q) => (q.key === next.key ? next : q)),
                  });
                }}
                {...(draft.questions.length > 1 && {
                  onRemove: () => {
                    set({ questions: draft.questions.filter((q) => q.key !== question.key) });
                    // Problems are placed by position, which has moved.
                    setProblems([]);
                  },
                })}
              />
              <Separator />
            </Stack>
          ))}
          {draft.questions.length < MAX_QUESTIONS && (
            <Stack direction="horizontal">
              <Button
                type="button"
                variant="ghost"
                size="sm"
                onClick={() => set({ questions: [...draft.questions, newQuestion()] })}
              >
                <Icon name="plus" size="xs" />
                Add question
              </Button>
            </Stack>
          )}

          <Collapsible open={advanced} onOpenChange={setAdvanced}>
            <CollapsibleTrigger asChild>
              <Button type="button" variant="ghost" size="sm">
                Advanced
                <Icon name={advanced ? 'chevron-up' : 'chevron-down'} size="2xs" />
              </Button>
            </CollapsibleTrigger>
            <CollapsibleContent>
              <Stack gap="comfortable" paddingTop="cozy">
                <FormField
                  label="Only grade runs where"
                  hint="Optional yes or no question. Runs it does not apply to are not graded."
                  {...at('applies_when')}
                >
                  <Textarea
                    autoResize
                    rows={2}
                    value={draft.appliesWhen}
                    onChange={(e) => set({ appliesWhen: e.target.value })}
                  />
                </FormField>
                <Stack gap="snug">
                  <Text size="caption" color="muted">
                    An answer passes when the model is sure of it from the first number on, fails up
                    to the second, and is uncertain between.
                  </Text>
                  <BandFields
                    value={
                      draft.band ?? {
                        pass: String(DEFAULT_BAND.pass),
                        fail: String(DEFAULT_BAND.fail),
                      }
                    }
                    onChange={(band) => set({ band })}
                    {...at('threshold')}
                  />
                </Stack>
              </Stack>
            </CollapsibleContent>
          </Collapsible>

          {newVersion && (
            <Callout variant="warning">
              <Stack role="status">
                <Text size="supporting">
                  Saving makes a new version of this Grader, and recent runs are graded again.
                </Text>
              </Stack>
            </Callout>
          )}
          {stale && (
            <Alert variant="error">
              <Stack gap="snug" align="start">
                {failure}
                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  onClick={() => void load()}
                  disabled={busy}
                >
                  Discard my changes and load it
                </Button>
              </Stack>
            </Alert>
          )}
          {!stale && failure && <Alert variant="error">{failure}</Alert>}
          {rest.map((p) => (
            <Alert key={`${p.field}-${p.message}`} variant="error">
              {p.message}
            </Alert>
          ))}
          {problems.length > rest.length && (
            <Text size="caption" color="status-error" role="alert">
              Nothing was saved. Correct the marked fields.
            </Text>
          )}
        </Form>
      </ModalBody>
      <ModalFooter>
        <Button type="button" variant="ghost" size={size} onClick={requestClose} disabled={busy}>
          Cancel
        </Button>
        <Button type="submit" form={formId} size={size} disabled={busy}>
          {busy ? 'Saving…' : grader ? 'Save changes' : 'Create Grader'}
        </Button>
      </ModalFooter>
      <ConfirmDialog
        open={confirmingDiscard}
        title="Discard unsaved changes?"
        description="What you entered in this Grader is lost."
        confirmLabel="Discard changes"
        onConfirm={onClose}
        onClose={() => setConfirmingDiscard(false)}
      />
    </Modal>
  );
}
