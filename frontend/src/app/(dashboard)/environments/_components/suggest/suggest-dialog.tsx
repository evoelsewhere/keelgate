'use client';

/**
 * @tier 3 — environments-scoped. Reads a connected repository, a public one or dropped files, and
 * hands back the ticked parts of what they ask for. Nothing is saved here.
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
  ModalFooter,
  ModalHeader,
  NativeSelect,
  SegmentedControl,
  Stack,
  Text,
} from '@keelgate/hades';
import { useIsDesktop } from '@keelgate/components';
import type { EnvironmentSuggestion, SuggestionRequest } from '@keelgate/shared/api';
import {
  readGitHubConnections,
  readRepositories,
  suggestEnvironment,
} from '../../_services/suggestions-api';
import { IMAGE_KEY, SIZE_KEY, SuggestionList, softwareKey } from './suggestion-list';
import type { RepositorySuggestion } from './suggest-from-repository';

type Source = 'connected' | 'public' | 'files';

const MAX_FILES = 40;
const MAX_FILE_BYTES = 256 * 1024;

/** The ticked parts. A part with no tick is left out, so it stays as the person chose it. */
export function picked(
  suggestion: EnvironmentSuggestion,
  ticked: ReadonlySet<string>,
): RepositorySuggestion {
  const software = suggestion.software
    .filter((choice) => ticked.has(softwareKey(choice.name)))
    .map(({ name, version }) => ({ name, ...(version && { version }) }));
  return {
    ...(ticked.has(IMAGE_KEY) &&
      suggestion.sandbox_image && { sandboxImage: suggestion.sandbox_image.name }),
    ...(software.length > 0 && { software }),
    ...(ticked.has(SIZE_KEY) &&
      suggestion.size && { size: suggestion.size.name as RepositorySuggestion['size'] }),
  };
}

/** Everything a file asks for is ticked; a default nothing asked for is not. */
const firstTicks = (suggestion: EnvironmentSuggestion) =>
  new Set([
    ...(suggestion.sandbox_image?.file ? [IMAGE_KEY] : []),
    ...suggestion.software.map((choice) => softwareKey(choice.name)),
    ...(suggestion.files.length ? [SIZE_KEY] : []),
  ]);

export function SuggestDialog({
  onClose,
  onApply,
}: {
  onClose: () => void;
  onApply: (suggestion: RepositorySuggestion) => void;
}) {
  const size = useIsDesktop() ? 'sm' : 'lg';
  const formId = useId();
  const [source, setSource] = useState<Source>('public');
  const [connections, setConnections] = useState<string[]>([]);
  const [connection, setConnection] = useState('');
  const [repositories, setRepositories] = useState<string[] | null>(null);
  const [repository, setRepository] = useState('');
  const [address, setAddress] = useState('');
  const [branch, setBranch] = useState('');
  const [folder, setFolder] = useState('');
  const [files, setFiles] = useState<File[]>([]);
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState<string | null>(null);
  const [result, setResult] = useState<EnvironmentSuggestion | null>(null);
  const [ticked, setTicked] = useState<ReadonlySet<string>>(new Set());

  // The connections are read once, when the dialog opens.
  useEffect(() => {
    let open = true;
    void readGitHubConnections().then((names) => {
      if (!open || names.length === 0) return;
      setConnections(names);
      setSource('connected');
      setConnection(names[0]!);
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

  /** A changed source makes the answer stale. */
  function changed() {
    setResult(null);
    setProblem(null);
  }

  function choose(name: string) {
    setConnection(name);
    setRepository('');
    setRepositories(null);
    changed();
  }

  const ready =
    source === 'files'
      ? files.length > 0
      : source === 'public'
        ? address.trim() !== ''
        : repository !== '';

  async function body(): Promise<SuggestionRequest | string> {
    if (source === 'files') {
      if (files.length > MAX_FILES) return `Choose at most ${MAX_FILES} files.`;
      const large = files.find((file) => file.size > MAX_FILE_BYTES);
      if (large) return `${large.name} is over 256 KiB.`;
      return {
        files: await Promise.all(
          files.map(async (file) => ({ name: file.name, content: await file.text() })),
        ),
      };
    }
    const where = {
      ...(branch.trim() && { branch: branch.trim() }),
      ...(folder.trim() && { folder: folder.trim() }),
    };
    return source === 'public'
      ? { repository: address.trim(), ...where }
      : { repository, connection, ...where };
  }

  async function read() {
    if (busy || !ready) return;
    setBusy(true);
    changed();
    const request = await body();
    if (typeof request === 'string') {
      setBusy(false);
      return setProblem(request);
    }
    const res = await suggestEnvironment(request);
    setBusy(false);
    if (!res.ok) return setProblem(res.message);
    setResult(res.data);
    setTicked(firstTicks(res.data));
  }

  const tick = (id: string, on: boolean) =>
    setTicked((now) => {
      const next = new Set(now);
      if (on) next.add(id);
      else next.delete(id);
      return next;
    });

  const nothing = result !== null && Object.keys(picked(result, ticked)).length === 0;

  return (
    <Modal open onClose={onClose} size="lg" dismissOnOutsideClick={false}>
      <ModalHeader
        title="Suggest from a repository"
        description="The files of a project say what it needs. Nothing is run or saved."
      />
      <ModalBody>
        <Form
          id={formId}
          aria-label="Suggest from a repository"
          gap="comfortable"
          noValidate
          onSubmit={(e) => {
            e.preventDefault();
            void read();
          }}
        >
          {/* The answer takes the place of the question, so that it is in view. */}
          {!result && (
            <Stack gap="comfortable">
              <SegmentedControl
                aria-label="Where the files are"
                value={source}
                onChange={(next) => {
                  setSource(next as Source);
                  changed();
                }}
                options={[
                  ...(connections.length
                    ? [{ value: 'connected' as const, label: 'Connected' }]
                    : []),
                  { value: 'public' as const, label: 'Public' },
                  { value: 'files' as const, label: 'Files' },
                ]}
              />
              {source === 'connected' && (
                <Stack gap="cozy">
                  <FormField label="GitHub connection">
                    <NativeSelect value={connection} onChange={(e) => choose(e.target.value)}>
                      {connections.map((name) => (
                        <option key={name} value={name}>
                          {name}
                        </option>
                      ))}
                    </NativeSelect>
                  </FormField>
                  <FormField
                    label="Repository"
                    hint={
                      repositories === null
                        ? 'Reading the list…'
                        : repositories.length === 0
                          ? 'You may read no repository through this connection.'
                          : 'The repositories you may read through it.'
                    }
                  >
                    <NativeSelect
                      value={repository}
                      onChange={(e) => {
                        setRepository(e.target.value);
                        changed();
                      }}
                    >
                      <option value="">Choose a repository</option>
                      {repositories?.map((name) => (
                        <option key={name} value={name}>
                          {name}
                        </option>
                      ))}
                    </NativeSelect>
                  </FormField>
                </Stack>
              )}
              {source === 'public' && (
                <FormField label="Repository" hint="A public repository of github.com.">
                  <Input
                    mono
                    value={address}
                    placeholder="owner/name"
                    onChange={(e) => {
                      setAddress(e.target.value);
                      changed();
                    }}
                  />
                </FormField>
              )}
              {source === 'files' ? (
                <FormField
                  label="Project files"
                  hint="Drop them here or choose them: compose.yaml, package.json, go.mod and the like."
                >
                  <Input
                    type="file"
                    multiple
                    onChange={(e) => {
                      setFiles([...(e.target.files ?? [])]);
                      changed();
                    }}
                  />
                </FormField>
              ) : (
                <Stack direction={{ base: 'vertical', sm: 'horizontal' }} gap="cozy">
                  <FormField label="Branch" hint="Empty for the default.">
                    <Input mono value={branch} onChange={(e) => setBranch(e.target.value)} />
                  </FormField>
                  <FormField label="Folder" hint="Such as apps/web.">
                    <Input mono value={folder} onChange={(e) => setFolder(e.target.value)} />
                  </FormField>
                </Stack>
              )}
            </Stack>
          )}
          {problem && <Alert variant="error">{problem}</Alert>}
          {result && <SuggestionList suggestion={result} ticked={ticked} onTick={tick} />}
          <Stack role="status">
            {busy && (
              <Text size="caption" color="muted">
                Reading the files…
              </Text>
            )}
          </Stack>
        </Form>
      </ModalBody>
      <ModalFooter>
        <Button variant="ghost" size={size} onClick={onClose}>
          Cancel
        </Button>
        {result ? (
          <>
            <Button type="button" variant="outline" size={size} onClick={changed}>
              Back
            </Button>
            <Button
              type="button"
              size={size}
              disabled={nothing}
              onClick={() => {
                onApply(picked(result, ticked));
                onClose();
              }}
            >
              Apply
            </Button>
          </>
        ) : (
          <Button type="submit" form={formId} size={size} disabled={busy || !ready}>
            {busy ? 'Reading…' : 'Read'}
          </Button>
        )}
      </ModalFooter>
    </Modal>
  );
}
