'use client';

/**
 * @tier 3: factories-scoped. Imports the agents, environments and triggers of a repository: choose
 * it, look at what would change, then import. Nothing is written before the last step.
 */

import { useId, useState } from 'react';
import {
  Alert,
  Button,
  Form,
  Modal,
  ModalBody,
  ModalFooter,
  ModalHeader,
  Stack,
  Text,
} from '@keelgate/hades';
import { useIsDesktop } from '@keelgate/components';
import type { RepositoryImport, RepositoryImportPreview } from '@keelgate/shared/api';
import { useRepositoryChoice } from '../../_hooks/use-repository-choice';
import { createImport, previewImport } from '../../_services/factories-api';
import { itemKey } from '../../_lib/repository-import';
import { RepositoryFields } from './repository-fields';
import { FIRST_OPTIONS, ImportPlan, replaceLabel, type ImportOptions } from './import-plan';

export interface ImportDialogProps {
  onClose: () => void;
  onImported: (imported: RepositoryImport) => void;
  /** The platform gave no answer, so what the page shows may be out of date. */
  onUnanswered: () => void;
}

export function ImportDialog({ onClose, onImported, onUnanswered }: ImportDialogProps) {
  const desktop = useIsDesktop();
  const size = desktop ? 'sm' : 'lg';
  const formId = useId();
  const hintId = useId();
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState<string | null>(null);
  const [preview, setPreview] = useState<RepositoryImportPreview | null>(null);
  const [options, setOptions] = useState<ImportOptions>(FIRST_OPTIONS);

  const choice = useRepositoryChoice(setProblem);
  const { connections, connection, repository, branches, branch } = choice;

  const request = { connection, repository, ...(branch && { branch }) };

  async function look() {
    if (busy || !repository) return;
    setBusy(true);
    setProblem(null);
    const res = await previewImport(request);
    setBusy(false);
    if (!res.ok) return setProblem(res.message);
    setOptions(FIRST_OPTIONS);
    setPreview(res.data);
  }

  async function importNow() {
    if (busy || !preview) return;
    setBusy(true);
    setProblem(null);
    const res = await createImport({
      ...request,
      commit: preview.commit,
      follow: options.follow,
      take_over: options.takeOver
        ? preview.items.filter((i) => i.action === 'take_over').map(itemKey)
        : [],
      start_triggers: options.startTriggers,
    });
    setBusy(false);
    if (!res.ok) {
      // Without an answer of the platform nobody knows how far it came.
      const unknown = res.status === 0 || res.status >= 500;
      if (unknown) onUnanswered();
      return setProblem(
        unknown
          ? `The server gave no answer${res.status ? ` (${res.status})` : ''}. Some items may be in place already, so go back and look at the changes again first.`
          : res.message,
      );
    }
    onImported(res.data);
    onClose();
  }

  const existing = preview?.items.filter((i) => i.action === 'take_over').length ?? 0;
  /** Why the button does nothing yet. The dialog says the rest about a repository that is imported. */
  const missing =
    preview === null
      ? connections?.length && !repository
        ? 'Choose a repository.'
        : null
      : preview.import_id === undefined && existing > 0 && !options.takeOver
        ? `To import, agree to “${replaceLabel(existing)}”.`
        : null;
  const blocked = preview ? preview.import_id !== undefined || missing !== null : !repository;
  // An import cannot be stopped half way, so nothing closes the dialog until it is done.
  const importing = busy && preview !== null;
  const status = (
    <Stack role="status" id={hintId} grow minWidth="none">
      <Text size="caption" color="muted" style={{ lineHeight: 1.4 }}>
        {busy
          ? preview
            ? 'Importing. An agent takes a few seconds to set up…'
            : 'Reading the repository…'
          : missing}
      </Text>
    </Stack>
  );

  return (
    <Modal
      open
      onClose={importing ? () => undefined : onClose}
      size={preview && preview.import_id === undefined ? 'wide' : 'xl'}
      dismissOnOutsideClick={false}
    >
      <ModalHeader
        title="Import factory"
        description="Bring in the agents, environments and triggers a GitHub repository declares."
      />
      <ModalBody>
        <Form
          id={formId}
          aria-label="Import factory"
          gap="comfortable"
          noValidate
          onSubmit={(e) => {
            e.preventDefault();
            void (preview ? importNow() : look());
          }}
        >
          {connections?.length === 0 && (
            <Alert variant="info">
              There is no GitHub connection to read a repository through. Add one under Connections
              first.
            </Alert>
          )}
          {!preview && connections !== null && connections.length > 0 && (
            <RepositoryFields
              choice={choice}
              hint="It needs a keelgate.yml at its root, which names the folders to import."
              followDefault
            />
          )}
          {preview && (
            <ImportPlan
              preview={preview}
              branch={branch || branches?.default || ''}
              options={options}
              onChange={setOptions}
              disabled={busy}
            />
          )}
        </Form>
      </ModalBody>
      {/* Beside the buttons and not in the part that scrolls, where nobody would see it. */}
      {(problem || !desktop) && (
        <Stack paddingInline="comfortable" paddingTop="snug" gap="snug" shrink>
          {problem && <Alert variant="error">{problem}</Alert>}
          {!desktop && status}
        </Stack>
      )}
      <ModalFooter>
        {desktop && status}
        <Button variant="ghost" size={size} disabled={importing} onClick={onClose}>
          Cancel
        </Button>
        {preview && (
          <Button
            type="button"
            variant="outline"
            size={size}
            disabled={busy}
            onClick={() => {
              setPreview(null);
              setProblem(null);
            }}
          >
            Back
          </Button>
        )}
        <Button
          type="submit"
          form={formId}
          size={size}
          disabled={busy || blocked}
          aria-describedby={hintId}
        >
          {preview ? 'Import' : 'Look at the changes'}
        </Button>
      </ModalFooter>
    </Modal>
  );
}
