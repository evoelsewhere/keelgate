'use client';

/**
 * @tier 3 · agents/[slug]-scoped. Adds a case, or changes one. A refused save keeps what was typed.
 * The run page opens it with the first message of a run. Nothing is saved before the person says so.
 */

import { useId, useState } from 'react';
import {
  Alert,
  Button,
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
  Stack,
  Text,
  Textarea,
} from '@keelgate/hades';
import { useIsDesktop } from '@keelgate/components';
import type { CaseBody, CaseQuestion, EvalCase } from '@keelgate/shared/api';
import {
  BLANK_CASE,
  MAX_QUESTIONS,
  caseProblems,
  contentOf,
  type CaseProblems,
} from '../../_lib/eval-form';
import { addCase, changeCase, evalFailure } from '../_services/evals-api';

function QuestionFields({
  number,
  value,
  onChange,
  onRemove,
}: {
  number: number;
  value: CaseQuestion;
  onChange: (next: CaseQuestion) => void;
  onRemove: () => void;
}) {
  return (
    <Stack direction="horizontal" align="end" gap="snug" wrap>
      <Stack grow style={{ minWidth: '14rem' }}>
        <FormField label={`Question ${number}`} labelSize="xs">
          <Input
            value={value.question}
            placeholder="Did it name the caller that breaks?"
            onChange={(e) => onChange({ ...value, question: e.target.value })}
          />
        </FormField>
      </Stack>
      <Stack style={{ width: '7rem' }}>
        <FormField label="Right answer" labelSize="xs">
          <NativeSelect
            value={value.expect ? 'yes' : 'no'}
            onChange={(e) => onChange({ ...value, expect: e.target.value === 'yes' })}
          >
            <option value="yes">Yes</option>
            <option value="no">No</option>
          </NativeSelect>
        </FormField>
      </Stack>
      <Button
        type="button"
        variant="ghost"
        size="icon"
        aria-label={`Remove question ${number}`}
        onClick={onRemove}
      >
        <Icon name="trash" size="xs" />
      </Button>
    </Stack>
  );
}

export function EvalCaseEditor({
  agentTypeId,
  evalCase,
  from,
  onClose,
  onSaved,
  onStale,
}: {
  agentTypeId: string;
  /** The case to change; absent to add one. */
  evalCase?: EvalCase;
  /** The run a new case is taken from, with its first message. */
  from?: { runId: string; message: string };
  onClose: () => void;
  onSaved: (saved: EvalCase) => void;
  /** Reads the case as it is now, null when it is gone or could not be read. */
  onStale?: () => Promise<EvalCase | null>;
}) {
  const size = useIsDesktop() ? 'sm' : 'lg';
  const formId = useId();
  const [seen, setSeen] = useState(evalCase);
  const [draft, setDraft] = useState<CaseBody>(() =>
    evalCase ? contentOf(evalCase) : { ...BLANK_CASE, message: from?.message ?? '' },
  );
  const [start] = useState(draft);
  const [problems, setProblems] = useState<CaseProblems>({});
  const [failure, setFailure] = useState<string | null>(null);
  const [stale, setStale] = useState(false);
  const [busy, setBusy] = useState(false);
  const [confirmingDiscard, setConfirmingDiscard] = useState(false);

  const set = (patch: Partial<CaseBody>) => {
    setDraft((d) => ({ ...d, ...patch }));
    setProblems((p) => ({ ...p, ...Object.fromEntries(Object.keys(patch).map((k) => [k, ''])) }));
  };
  const at = (field: keyof CaseProblems) =>
    problems[field] ? { error: problems[field] as string } : {};
  const title = evalCase ? 'Edit case' : from ? 'Save as case' : 'Add a case';

  const requestClose = () => {
    if (JSON.stringify(draft) === JSON.stringify(start)) onClose();
    else setConfirmingDiscard(true);
  };

  async function save() {
    if (busy) return;
    setFailure(null);
    const found = caseProblems(draft);
    setProblems(found);
    if (Object.keys(found).length) return;
    setBusy(true);
    const res = seen
      ? await changeCase(seen.id, {
          ...draft,
          revision: seen.revision,
          updated_at: seen.updated_at,
        })
      : await addCase(agentTypeId, { ...draft, ...(from && { from_run_id: from.runId }) });
    if (res.ok) {
      setBusy(false);
      return onSaved(res.data);
    }
    // The same code says that a comparison runs, and then the case is as the reader saw it.
    const now = seen && res.status === 409 ? ((await onStale?.()) ?? null) : null;
    setBusy(false);
    if (seen && now && now.updated_at !== seen.updated_at) {
      setSeen(now);
      setStale(true);
      return;
    }
    setFailure(evalFailure(res));
  }

  return (
    <Modal
      open
      onClose={busy ? () => undefined : requestClose}
      size="wide"
      dismissOnOutsideClick={false}
    >
      <ModalHeader title={title} />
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
          {stale && seen && (
            <Alert variant="error">
              <Stack gap="snug" align="start">
                <Text size="supporting">
                  Somebody else changed this case. What you typed is kept, and the next save
                  replaces theirs.
                </Text>
                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  disabled={busy}
                  onClick={() => {
                    setDraft(contentOf(seen));
                    setProblems({});
                    setStale(false);
                  }}
                >
                  Discard my changes and load it
                </Button>
              </Stack>
            </Alert>
          )}
          <FormField label="Name" {...at('name')}>
            <Input
              value={draft.name}
              placeholder="Finds the caller that still divides by 1000"
              onChange={(e) => set({ name: e.target.value })}
            />
          </FormField>
          <ModalColumns>
            <FormField
              label="First message"
              hint="It must hold everything the agent needs, such as the text of an issue, since a trial reaches nothing outside."
              {...at('message')}
            >
              <Textarea
                resize="vertical"
                rows={8}
                value={draft.message}
                onChange={(e) => set({ message: e.target.value })}
              />
            </FormField>
            <Stack gap="comfortable">
              <FormField
                label="Prepare command"
                hint="Optional. It runs once with the agent's own access and fills the current folder, which each trial then starts with."
                {...at('prepare_command')}
              >
                <Textarea
                  mono
                  resize="vertical"
                  rows={3}
                  spellCheck={false}
                  value={draft.prepare_command}
                  placeholder="gh repo clone example-org/geo-utils . -- --branch before-fix"
                  onChange={(e) => set({ prepare_command: e.target.value })}
                />
              </FormField>
              <FormField
                label="Check command"
                hint="It runs in the workspace when the agent is done. The case passes with exit code 0."
                {...at('check_command')}
              >
                <Textarea
                  mono
                  resize="vertical"
                  rows={3}
                  spellCheck={false}
                  value={draft.check_command}
                  placeholder="go test ./geo/..."
                  onChange={(e) => set({ check_command: e.target.value })}
                />
              </FormField>
            </Stack>
          </ModalColumns>
          <Stack gap="cozy" role="group" aria-label="Questions">
            <Stack gap="tight">
              <Text size="supporting" weight="emphasis">
                Questions
              </Text>
              <Text size="caption" color="muted">
                Optional. A model answers them about each run. They advise and decide nothing.
              </Text>
            </Stack>
            {draft.questions.map((question, i) => (
              <QuestionFields
                key={i}
                number={i + 1}
                value={question}
                onChange={(next) =>
                  set({ questions: draft.questions.map((q, at) => (at === i ? next : q)) })
                }
                onRemove={() => set({ questions: draft.questions.filter((_, at) => at !== i) })}
              />
            ))}
            {problems.questions && (
              <Text size="caption" color="status-error" role="alert">
                {problems.questions}
              </Text>
            )}
            {draft.questions.length < MAX_QUESTIONS && (
              <Stack direction="horizontal">
                <Button
                  type="button"
                  variant="ghost"
                  size="sm"
                  onClick={() =>
                    set({ questions: [...draft.questions, { question: '', expect: true }] })
                  }
                >
                  <Icon name="plus" size="xs" />
                  Add question
                </Button>
              </Stack>
            )}
          </Stack>
          {failure && <Alert variant="error">{failure}</Alert>}
        </Form>
      </ModalBody>
      <ModalFooter>
        <Button variant="ghost" size={size} onClick={requestClose} disabled={busy}>
          Cancel
        </Button>
        <Button type="submit" form={formId} size={size} disabled={busy}>
          {busy ? 'Saving…' : evalCase ? 'Save changes' : 'Save case'}
        </Button>
      </ModalFooter>
      <ConfirmDialog
        open={confirmingDiscard}
        title="Discard what you typed?"
        description={evalCase ? 'The case stays as it was.' : 'No case is saved.'}
        confirmLabel="Discard"
        onConfirm={onClose}
        onClose={() => setConfirmingDiscard(false)}
      />
    </Modal>
  );
}
