'use client';

/**
 * @tier 3: factories-scoped. Puts a factory of the console into a repository: where it goes, what goes along and what stays,
 * then a pull request.
 */

import { useEffect, useId, useState } from 'react';
import {
  Alert,
  Button,
  Form,
  FormField,
  Input,
  Modal,
  ModalBody,
  ModalColumns,
  ModalFooter,
  ModalHeader,
  Skeleton,
  Stack,
  Text,
} from '@keelgate/hades';
import type { Factory, FactoryFiles } from '@keelgate/shared/api';
import { plural } from '@keelgate/utils';
import { useRepositoryChoice } from '../../_hooks/use-repository-choice';
import { openExport, readFiles } from '../../_services/factories-api';
import { RepositoryFields } from '../imports/repository-fields';

/** One word for an item of each kind. */
const ONE = { agents: 'agent', triggers: 'trigger', environments: 'environment' } as const;

/** "2 agents, 1 trigger and 1 environment" of the files, which stand in one folder for each kind. */
function counts(files: FactoryFiles): string {
  const parts = (['agents', 'triggers', 'environments'] as const).flatMap((kind) => {
    const n = files.files.filter((f) => f.path.includes(`/${kind}/`)).length;
    return n > 0 ? [plural(n, ONE[kind], kind)] : [];
  });
  return parts.length > 1 ? `${parts.slice(0, -1).join(', ')} and ${parts.at(-1)}` : parts[0]!;
}

/** The folder that the server takes when none is named. */
const defaultFolder = (files: FactoryFiles) =>
  files.files.find((f) => f.path.includes('/'))?.path.split('/')[0] ?? '';

/** What goes along and what stays. */
function Contents({ files }: { files: FactoryFiles }) {
  return (
    <Stack gap="cozy">
      <Text size="supporting">{counts(files)} go into the repository, one file each.</Text>
      {files.notes.map((note) => (
        <Text key={note} size="caption" color="muted">
          {note}
        </Text>
      ))}
      {files.left_out.length > 0 && (
        <Alert variant="warning">
          <Stack gap="snug">
            <Text size="supporting" weight="emphasis">
              {plural(files.left_out.length, 'item stays', 'items stay')} here and{' '}
              {files.left_out.length === 1 ? 'goes' : 'go'} on working
            </Text>
            <Stack gap="snug" role="list" aria-label="What stays here">
              {files.left_out.map((l) => (
                <Stack key={`${l.kind}/${l.name}`} gap="none" role="listitem" minWidth="none">
                  <Text size="supporting" style={{ overflowWrap: 'anywhere' }}>
                    The {ONE[l.kind]} {l.name}
                  </Text>
                  <Text size="caption" color="muted" style={{ overflowWrap: 'anywhere' }}>
                    {l.why}
                  </Text>
                </Stack>
              ))}
            </Stack>
          </Stack>
        </Alert>
      )}
    </Stack>
  );
}

export interface ExportDialogProps {
  factory: Factory;
  onClose: () => void;
  onOpened: () => void;
}

export function ExportDialog({ factory, onClose, onOpened }: ExportDialogProps) {
  const formId = useId();
  const [problem, setProblem] = useState<string | null>(null);
  const [files, setFiles] = useState<FactoryFiles | null>(null);
  /** Why there is nothing to export. */
  const [unreadable, setUnreadable] = useState<string | null>(null);
  const [folder, setFolder] = useState('');
  const [busy, setBusy] = useState(false);
  const choice = useRepositoryChoice(setProblem);
  const branch = choice.branch || choice.branches?.default || '';

  useEffect(() => {
    let open = true;
    void readFiles(factory.id).then((res) => {
      if (!open) return;
      if (res.ok) setFiles(res.data);
      else setUnreadable(res.message);
    });
    return () => {
      open = false;
    };
  }, [factory.id]);

  const ready = files !== null && choice.repository !== '' && branch !== '';

  async function send() {
    if (busy || !ready) return;
    setBusy(true);
    setProblem(null);
    const res = await openExport(factory.id, {
      connection: choice.connection,
      repository: choice.repository,
      branch,
      folder: folder.trim(),
    });
    setBusy(false);
    if (!res.ok) return setProblem(res.message);
    onOpened();
  }

  return (
    <Modal open onClose={onClose} size="wide" dismissOnOutsideClick={false}>
      <ModalHeader
        title={`Export ${factory.name}`}
        description="Opens a pull request with the files of this factory. Once it is merged, the factory follows the branch and is changed there."
      />
      <ModalBody>
        <Form
          id={formId}
          aria-label="Export to a repository"
          gap="comfortable"
          noValidate
          onSubmit={(e) => {
            e.preventDefault();
            void send();
          }}
        >
          {choice.connections?.length === 0 && (
            <Alert variant="info">
              There is no GitHub connection to write to a repository through. Add one under
              Integrations first.
            </Alert>
          )}
          <ModalColumns>
            {!!choice.connections?.length && (
              <Stack gap="cozy">
                <RepositoryFields
                  choice={choice}
                  hint="One without a keelgate.yml. You need the right to write to it."
                />
                <FormField
                  label="Folder"
                  id="export-folder"
                  hint="Holds the agents, triggers and environments. keelgate.yml goes to the root. Leave it empty for the usual one."
                >
                  <Input
                    id="export-folder"
                    value={folder}
                    onChange={(e) => setFolder(e.target.value)}
                    placeholder={files ? defaultFolder(files) : ''}
                  />
                </FormField>
              </Stack>
            )}
            {files ? (
              <Contents files={files} />
            ) : unreadable ? (
              <Alert variant="error">{unreadable}</Alert>
            ) : (
              <Stack role="status" aria-label="Reading the factory" aria-busy="true">
                <Skeleton shape="block" width="full" size="md" />
              </Stack>
            )}
          </ModalColumns>
        </Form>
      </ModalBody>
      {problem && (
        <Stack paddingInline="comfortable" paddingTop="snug" shrink>
          <Alert variant="error">{problem}</Alert>
        </Stack>
      )}
      <ModalFooter>
        <Button variant="ghost" size="sm" onClick={onClose}>
          Cancel
        </Button>
        <Button type="submit" form={formId} size="sm" disabled={busy || !ready}>
          {busy ? 'Opening…' : 'Open pull request'}
        </Button>
      </ModalFooter>
    </Modal>
  );
}
