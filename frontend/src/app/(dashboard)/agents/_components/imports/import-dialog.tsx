'use client';

/**
 * @tier 3 — agents-scoped. Imports the agents, environments and triggers of a repository: choose
 * it, look at what would change, then import. Nothing is written before the last step.
 */

import { useEffect, useId, useState } from 'react';
import {
  Alert,
  Button,
  Form,
  FormField,
  Modal,
  ModalBody,
  ModalFooter,
  ModalHeader,
  NativeSelect,
  Stack,
  Text,
} from '@keelgate/hades';
import { useIsDesktop } from '@keelgate/components';
import type {
  RepositoryBranches,
  RepositoryImport,
  RepositoryImportPreview,
} from '@keelgate/shared/api';
import {
  readGitHubConnections,
  readRepositories,
} from '../../../environments/_services/suggestions-api';
import { createImport, previewImport, readBranches } from '../../_services/repository-imports-api';
import { itemKey } from '../../_lib/repository-import';
import { ImportPlan, FIRST_OPTIONS, type ImportOptions } from './import-plan';

export interface ImportDialogProps {
  onClose: () => void;
  onImported: (imported: RepositoryImport) => void;
}

export function ImportDialog({ onClose, onImported }: ImportDialogProps) {
  const size = useIsDesktop() ? 'sm' : 'lg';
  const formId = useId();
  /** null while the connections are read. */
  const [connections, setConnections] = useState<string[] | null>(null);
  const [connection, setConnection] = useState('');
  const [repositories, setRepositories] = useState<string[] | null>(null);
  const [repository, setRepository] = useState('');
  /** null while the branches of the chosen repository are read. */
  const [branches, setBranches] = useState<RepositoryBranches | null>(null);
  /** "" follows the default branch, whatever its name is later. */
  const [branch, setBranch] = useState('');
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState<string | null>(null);
  const [preview, setPreview] = useState<RepositoryImportPreview | null>(null);
  const [options, setOptions] = useState<ImportOptions>(FIRST_OPTIONS);

  // The connections are read once, when the dialog opens.
  useEffect(() => {
    let open = true;
    void readGitHubConnections().then((names) => {
      if (!open) return;
      setConnections(names);
      setConnection(names[0] ?? '');
    });
    return () => {
      open = false;
    };
  }, []);

  useEffect(() => {
    if (!connection) return;
    let open = true;
    void readRepositories(connection).then((res) => {
      if (!open) return;
      setRepositories(res.ok ? res.data.repositories : []);
      if (!res.ok) setProblem(res.message);
    });
    return () => {
      open = false;
    };
  }, [connection]);

  useEffect(() => {
    if (!connection || !repository) return;
    let open = true;
    void readBranches(connection, repository).then((res) => {
      if (!open) return;
      setBranches(res.ok ? res.data : { branches: [] });
      if (!res.ok) setProblem(res.message);
    });
    return () => {
      open = false;
    };
  }, [connection, repository]);

  function chooseRepository(name: string) {
    setRepository(name);
    setBranches(null);
    setBranch('');
    setProblem(null);
  }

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
    if (!res.ok) return setProblem(res.message);
    onImported(res.data);
    onClose();
  }

  const needsConsent = preview?.items.some((i) => i.action === 'take_over') && !options.takeOver;
  const blocked = preview !== null && (preview.import_id !== undefined || !!needsConsent);
  const hint =
    repositories === null
      ? 'Reading the list…'
      : repositories.length === 0
        ? 'You may read no repository through this connection.'
        : 'It needs a keelgate.yml at its root, which names the folders to import.';

  return (
    <Modal open onClose={onClose} size="xl" dismissOnOutsideClick={false}>
      <ModalHeader
        title="Import from repository"
        description="Bring in the agents, environments and triggers a GitHub repository declares."
      />
      <ModalBody>
        <Form
          id={formId}
          aria-label="Import from repository"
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
            <Stack gap="cozy">
              <FormField label="GitHub connection">
                <NativeSelect
                  value={connection}
                  onChange={(e) => {
                    setConnection(e.target.value);
                    setRepositories(null);
                    chooseRepository('');
                  }}
                >
                  {connections.map((name) => (
                    <option key={name} value={name}>
                      {name}
                    </option>
                  ))}
                </NativeSelect>
              </FormField>
              <FormField label="Repository" hint={hint}>
                <NativeSelect value={repository} onChange={(e) => chooseRepository(e.target.value)}>
                  <option value="">Choose a repository</option>
                  {repositories?.map((name) => (
                    <option key={name} value={name}>
                      {name}
                    </option>
                  ))}
                </NativeSelect>
              </FormField>
              <FormField
                label="Branch"
                {...(repository && branches === null && { hint: 'Reading the branches…' })}
              >
                <NativeSelect
                  value={branch}
                  disabled={!repository || branches === null}
                  onChange={(e) => setBranch(e.target.value)}
                >
                  <option value="">
                    {branches?.default ? `Default (${branches.default})` : 'Default branch'}
                  </option>
                  {branches?.branches.map((name) => (
                    <option key={name} value={name}>
                      {name}
                    </option>
                  ))}
                </NativeSelect>
              </FormField>
            </Stack>
          )}
          {preview && (
            <ImportPlan
              preview={preview}
              branch={branch || (preview && branches?.default) || ''}
              options={options}
              onChange={setOptions}
              disabled={busy}
            />
          )}
          {problem && <Alert variant="error">{problem}</Alert>}
          <Stack role="status">
            {busy && (
              <Text size="caption" color="muted">
                {preview
                  ? 'Importing. An agent takes a few seconds to set up…'
                  : 'Reading the repository…'}
              </Text>
            )}
          </Stack>
        </Form>
      </ModalBody>
      <ModalFooter>
        <Button variant="ghost" size={size} onClick={onClose}>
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
          disabled={busy || (preview ? blocked : !repository)}
        >
          {preview ? 'Import' : 'Look at the changes'}
        </Button>
      </ModalFooter>
    </Modal>
  );
}
