'use client';

/**
 * @tier 3 — catalogs-scoped. Adding to the library: a well-known marketplace, a repository address or
 * files. Each starts a preview, which opens as a page.
 */

import { useEffect, useId, useRef, useState } from 'react';
import { useRouter } from 'next/navigation';
import {
  Alert,
  Button,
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
  OrbitalLoader,
  SectionLabel,
  Stack,
  Text,
  type IconName,
} from '@keelgate/hades';
import { readIntegrationsList } from '@keelgate/components';
import { APP_ROUTES } from '@keelgate/lib/routing';
import type { Integration } from '@keelgate/shared/api';
import { createDraft, uploadFiles } from '../_services/sources-api';
import { draftQuery } from '../_types/sources';
import { uploadable, type UploadFile } from '../_utils/upload-files';
import { DropArea } from './drop-area';

/** The marketplaces the decision record names, each with the mark of the tool it is made for. */
export const KNOWN_MARKETPLACES: { address: string; title: string; icon: IconName }[] = [
  { address: 'anthropics/claude-plugins-official', title: 'Claude Code plugins', icon: 'claude' },
  { address: 'anthropics/skills', title: 'Claude skills', icon: 'claude' },
  { address: 'openai/plugins', title: 'Codex plugins', icon: 'codex' },
  { address: 'cursor/plugins', title: 'Cursor plugins', icon: 'cursor' },
  { address: 'github/awesome-copilot', title: 'Copilot plugins', icon: 'github' },
];

/** The GitHub integrations that are connected; none for a person who may not list them. */
function useGithubIntegrations(enabled: boolean): Integration[] {
  const [integrations, setIntegrations] = useState<Integration[]>([]);
  useEffect(() => {
    let mounted = true;
    if (!enabled) return;
    void readIntegrationsList().then(({ ok, body }) => {
      if (!mounted || !ok) return;
      setIntegrations(
        (body.data?.integrations ?? []).filter(
          (i) => i.provider === 'github' && i.state !== 'connecting',
        ),
      );
    });
    return () => {
      mounted = false;
    };
  }, [enabled]);
  return integrations;
}

interface Props {
  onClose: () => void;
  /** Offers the files only, to upload a skill again. */
  uploadOnly?: boolean;
  /** A repository address to start with. */
  initialAddress?: string;
}

/** Mount it only while it is open. */
export function AddSkillsDialog({ onClose, uploadOnly = false, initialAddress = '' }: Props) {
  const router = useRouter();
  const formId = useId();
  const [address, setAddress] = useState(initialAddress);
  const [integration, setIntegration] = useState('');
  /** What is being read, for the person who waits. */
  const [reading, setReading] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);
  const integrations = useGithubIntegrations(!uploadOnly);
  // An answer that comes after the dialog was closed must not lead anywhere.
  const open = useRef(false);
  useEffect(() => {
    open.current = true;
    return () => {
      open.current = false;
    };
  }, []);

  async function preview(from: string) {
    if (reading) return;
    setReading(`Reading ${from}…`);
    setError(null);
    const request = { address: from, ...(integration && { integration }) };
    const res = await createDraft(request);
    if (!open.current) return;
    if (res.error) {
      setReading(null);
      setError(res.error.message);
      return;
    }
    router.push(APP_ROUTES.catalogs.draft(res.data.id, draftQuery(request)));
  }

  async function upload(files: UploadFile[]) {
    if (reading) return;
    const checked = uploadable(files);
    if ('problem' in checked) {
      setError(checked.problem);
      return;
    }
    setReading('Uploading…');
    setError(null);
    const res = await uploadFiles(checked.files);
    if (!open.current) return;
    if (res.error) {
      setReading(null);
      setError(res.error.message);
      return;
    }
    router.push(APP_ROUTES.catalogs.draft(res.data.id, 'upload=1'));
  }

  const dropArea = (
    <Stack gap="snug">
      {!uploadOnly && <SectionLabel>Or upload a skill or a plugin</SectionLabel>}
      <DropArea disabled={!!reading} onFiles={(files) => void upload(files)} />
    </Stack>
  );

  return (
    <Modal open onClose={onClose} size={uploadOnly ? 'lg' : 'wide'} dismissOnOutsideClick={false}>
      <ModalHeader
        title={uploadOnly ? 'Upload skills and plugins' : 'Add skills and plugins'}
        description="Plugins come whole, with their commands, hooks and servers. You see it all before anything is saved."
      />
      <ModalBody>
        {uploadOnly ? (
          dropArea
        ) : (
          <ModalColumns>
            <Stack gap="relaxed">
              <Form
                id={formId}
                aria-label="Repository"
                gap="comfortable"
                noValidate
                onSubmit={(e) => {
                  e.preventDefault();
                  if (address.trim()) void preview(address.trim());
                  else setError('Enter a repository, such as owner/repo.');
                }}
              >
                <FormField
                  label="Repository or marketplace on GitHub"
                  hint="owner/repo, owner/repo@ref, or a link to a branch, tag or folder."
                >
                  <Input
                    mono
                    placeholder="owner/repo"
                    value={address}
                    disabled={!!reading}
                    onChange={(e) => setAddress(e.target.value)}
                  />
                </FormField>
                {integrations.length > 0 && (
                  <FormField label="Read with" hint="A private repository needs an integration.">
                    <NativeSelect
                      value={integration}
                      disabled={!!reading}
                      onChange={(e) => setIntegration(e.target.value)}
                    >
                      <option value="">No integration, a public repository</option>
                      {integrations.map((i) => (
                        <option key={i.name} value={i.name}>
                          {i.display_name || i.name}
                        </option>
                      ))}
                    </NativeSelect>
                  </FormField>
                )}
                <Stack direction="horizontal">
                  <Button type="submit" size="sm" disabled={!!reading}>
                    Preview
                  </Button>
                </Stack>
              </Form>
              {dropArea}
            </Stack>
            <Stack gap="snug">
              <SectionLabel>Well-known marketplaces</SectionLabel>
              <Stack gap="none">
                {KNOWN_MARKETPLACES.map((m) => (
                  <Button
                    key={m.address}
                    variant="ghost"
                    size="tile"
                    disabled={!!reading}
                    aria-label={`${m.title}, ${m.address}`}
                    onClick={() => void preview(m.address)}
                  >
                    <Stack
                      direction="horizontal"
                      align="center"
                      gap="cozy"
                      padding="snug"
                      grow
                      minWidth="none"
                    >
                      <Icon name={m.icon} size="sm" />
                      <Stack gap="tight" grow minWidth="none" textAlign="start">
                        <Text as="span" size="supporting">
                          {m.title}
                        </Text>
                        <Text
                          as="span"
                          size="caption"
                          color="subtle"
                          mono
                          style={{ overflowWrap: 'anywhere' }}
                        >
                          {m.address}
                        </Text>
                      </Stack>
                      <Icon name="chevron-right" size="xs" color="subtle" label="" />
                    </Stack>
                  </Button>
                ))}
              </Stack>
            </Stack>
          </ModalColumns>
        )}
      </ModalBody>
      {/* What is read and what failed stay in view, wherever the body is scrolled to. */}
      <ModalFooter justify="between">
        <Stack grow minWidth="none" gap="snug">
          <Stack role="status" direction="horizontal" align="center" gap="snug">
            {reading && (
              <>
                <OrbitalLoader size="sm" />
                <Text size="supporting" color="muted">
                  {reading}
                </Text>
              </>
            )}
          </Stack>
          {error && (
            <Alert variant="error">
              <Text size="supporting">{error}</Text>
            </Alert>
          )}
        </Stack>
        <Button variant="ghost" size="sm" onClick={onClose}>
          Cancel
        </Button>
      </ModalFooter>
    </Modal>
  );
}
