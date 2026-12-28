'use client';

/**
 * @tier 3 · memory-scoped. Adds a memory, edits one, or edits a proposal and accepts it. A refused
 * save keeps what was typed. When somebody else changed the memory meanwhile, the form says so and
 * the next save goes over the newer copy.
 */

import { useId, useState } from 'react';
import {
  Alert,
  Button,
  ConfirmDialog,
  Form,
  FormField,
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
import { useIsDesktop, useTimeZone } from '@keelgate/components';
import type { Memory, MemoryOwner } from '@keelgate/shared/api';
import { fmtDate } from '@keelgate/utils';
import { visible } from '../../catalogs/_utils/visible';
import {
  bodyOf,
  changeOf,
  draftOf,
  problemsOf,
  rebase,
  writeOf,
  type MemoryDraft,
  type MemoryProblems,
} from '../_lib/memory-form';
import { DAYS, MAX_SOURCES, MAX_TEXT, isSuggested, lengthOf } from '../_lib/memory-words';
import { addMemory, changeMemory, isStale, memoryFailure } from '../_services/memories-api';
import { OutsideWarning } from './memory-text';

/** What became of a memory while its form was open. */
const MEANWHILE: Partial<Record<Memory['state'], string>> = {
  active: 'It is in use now.',
  retired: 'It is retired now, and a save brings it back.',
  rejected: 'It is rejected now, and a save brings it back.',
};

function wordsFor(memory: Memory | undefined) {
  if (!memory) return { title: 'Add a memory', save: 'Add memory' };
  if (memory.state === 'proposed') return { title: 'Edit and accept', save: 'Accept' };
  if (memory.state === 'active') return { title: 'Edit memory', save: 'Save changes' };
  return { title: 'Edit memory', save: 'Save and restore' };
}

export function MemoryEditor({
  owner,
  memory,
  maxText = MAX_TEXT,
  onClose,
  onSaved,
  onStale,
}: {
  /** Whose memory it is. Null asks for a repository. */
  owner: MemoryOwner | null;
  /** The memory to change; absent to add one. */
  memory?: Memory;
  maxText?: number;
  onClose: () => void;
  onSaved: (memory: Memory) => void;
  /** Reads the memory as it is now, null when it is gone or could not be read. */
  onStale?: () => Promise<Memory | null>;
}) {
  const size = useIsDesktop() ? 'sm' : 'lg';
  const formId = useId();
  const timeZone = useTimeZone();
  // The copy a save names. It becomes the newer one after a conflict.
  const [seen, setSeen] = useState(memory);
  const [draft, setDraft] = useState(() => draftOf(memory));
  const [problems, setProblems] = useState<MemoryProblems>({});
  const [failure, setFailure] = useState<string | null>(null);
  const [stale, setStale] = useState(false);
  const [busy, setBusy] = useState(false);
  const [confirmingDiscard, setConfirmingDiscard] = useState(false);

  // A field that is typed in is no longer the one that was refused.
  const set = (patch: Partial<MemoryDraft>) => {
    setDraft((d) => ({ ...d, ...patch }));
    setProblems((p) => ({ ...p, ...Object.fromEntries(Object.keys(patch).map((k) => [k, ''])) }));
  };
  const words = wordsFor(seen);
  const asksRepository = owner === null && !memory;
  const length = lengthOf(draft.text);
  const keepsEnd = seen?.state === 'active' && !seen.expired;

  const requestClose = () => {
    if (JSON.stringify(draft) === JSON.stringify(draftOf(seen))) onClose();
    else setConfirmingDiscard(true);
  };

  async function save() {
    if (busy) return;
    setFailure(null);
    const found = problemsOf(draft, maxText, asksRepository);
    setProblems(found);
    if (Object.keys(found).length) return;
    const change = seen && changeOf(seen, draft);
    if (seen && !change) return onClose();
    setBusy(true);
    const res =
      seen && change ? await changeMemory(seen.id, change) : await addMemory(writeOf(draft, owner));
    if (res.ok) {
      setBusy(false);
      return onSaved(res.data);
    }
    const now = isStale(res) ? ((await onStale?.()) ?? null) : null;
    setBusy(false);
    if (seen && now) {
      setStale(true);
      setDraft(rebase(draft, seen, now));
      setSeen(now);
      return;
    }
    setFailure(memoryFailure(res));
  }

  return (
    <Modal
      open
      onClose={busy ? () => undefined : requestClose}
      size="wide"
      dismissOnOutsideClick={false}
    >
      <ModalHeader title={words.title} />
      <ModalBody>
        <Form
          id={formId}
          aria-label={words.title}
          gap="comfortable"
          noValidate
          onSubmit={(e) => {
            e.preventDefault();
            void save();
          }}
        >
          {stale && seen && (
            <Alert variant="error">
              <Stack gap="snug" align="start" minWidth="none">
                <Text size="supporting">
                  Somebody else changed this memory. What you typed is kept.{' '}
                  {memory?.state !== seen.state && MEANWHILE[seen.state]}
                </Text>
                {bodyOf(draft).text !== seen.text && (
                  <Text
                    size="caption"
                    color="muted"
                    preserveWhitespace
                    style={{ overflowWrap: 'anywhere', lineHeight: 1.5 }}
                  >
                    It says now: “{visible(seen.text)}”
                  </Text>
                )}
                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  disabled={busy}
                  onClick={() => {
                    setDraft(draftOf(seen));
                    setProblems({});
                    setStale(false);
                  }}
                >
                  Discard my changes and load it
                </Button>
              </Stack>
            </Alert>
          )}
          {seen?.state === 'proposed' && seen.trust === 'outside' && (
            <OutsideWarning suggested={isSuggested(seen)} />
          )}
          {asksRepository && (
            <FormField
              label="Repository"
              hint="As owner/name. Runs get the memories of repositories on GitHub alone."
              {...(problems.repository && { error: problems.repository })}
            >
              <Input
                mono
                value={draft.repository}
                placeholder="owner/name"
                autoCapitalize="none"
                spellCheck={false}
                onChange={(e) => set({ repository: e.target.value })}
              />
            </FormField>
          )}
          <ModalColumns>
            <FormField
              label="What runs should know"
              hint={`${length} of ${maxText} characters`}
              {...(length > maxText
                ? { error: `${length} of ${maxText} characters` }
                : problems.text && { error: problems.text })}
            >
              <Textarea
                resize="vertical"
                rows={5}
                value={draft.text}
                onChange={(e) => set({ text: e.target.value })}
              />
            </FormField>
            <FormField
              label="Why"
              hint="Optional. How you know it, so that the next person can check it."
              {...(problems.reason && { error: problems.reason })}
            >
              <Textarea
                resize="vertical"
                rows={3}
                value={draft.reason}
                onChange={(e) => set({ reason: e.target.value })}
              />
            </FormField>
            <FormField
              label="Sources"
              hint={`Optional. One on each line, ${MAX_SOURCES} at most, such as a link or a file.`}
              {...(problems.sources && { error: problems.sources })}
            >
              <Textarea
                resize="vertical"
                rows={4}
                value={draft.sources}
                onChange={(e) => set({ sources: e.target.value })}
              />
            </FormField>
            <FormField
              label="Ends"
              hint="Runs no longer get it then, unless somebody says that it is still true."
            >
              <NativeSelect value={draft.days} onChange={(e) => set({ days: e.target.value })}>
                {keepsEnd && <option value="">Keep {fmtDate(seen.expires_at, timeZone)}</option>}
                {DAYS.map((days) => (
                  <option key={days} value={days}>
                    In {days} days
                  </option>
                ))}
              </NativeSelect>
            </FormField>
          </ModalColumns>
          {seen?.state === 'proposed' && seen.replaces && seen.replaces.length > 0 && (
            <Text size="caption" color="muted">
              Accepting it retires the memories it replaces.
            </Text>
          )}
          {seen && seen.trust !== 'person' && (
            <Text size="caption" color="muted">
              When you change the text, it counts as written by a person: by you.
            </Text>
          )}
          {failure && <Alert variant="error">{failure}</Alert>}
        </Form>
      </ModalBody>
      <ModalFooter>
        <Button variant="ghost" size={size} onClick={requestClose} disabled={busy}>
          Cancel
        </Button>
        <Button type="submit" form={formId} size={size} disabled={busy}>
          {busy ? 'Saving…' : words.save}
        </Button>
      </ModalFooter>
      <ConfirmDialog
        open={confirmingDiscard}
        title="Discard what you typed?"
        description="The memory stays as it was."
        confirmLabel="Discard"
        onConfirm={onClose}
        onClose={() => setConfirmingDiscard(false)}
      />
    </Modal>
  );
}
