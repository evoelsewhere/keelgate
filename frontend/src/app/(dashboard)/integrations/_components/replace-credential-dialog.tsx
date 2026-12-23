'use client';

/**
 * @tier 3 — integrations-scoped. Replaces one credential of a console integration. The value is
 * write-only: it lives in this form only, and closing the dialog drops it.
 */

import { useId, useState } from 'react';
import {
  Alert,
  Anchor,
  Button,
  Form,
  FormField,
  Input,
  Modal,
  ModalBody,
  ModalFooter,
  ModalHeader,
  Text,
  Textarea,
} from '@keelgate/hades';
import { useIsDesktop } from '@keelgate/components';
import type { Integration } from '@keelgate/shared/api';
import { replaceIntegrationCredentials } from '../_services/integrations-api';

export type CredentialKind = 'private_key' | 'webhook_secret';

const WORDS: Record<CredentialKind, { title: string; label: string; help: string; save: string }> =
  {
    private_key: {
      title: 'Replace private key',
      label: 'New private key',
      help: 'Make a new key on the settings page of the app, under Private keys. GitHub downloads a file: paste all of its text here. Delete the old key there once this one is saved.',
      save: 'Save key',
    },
    webhook_secret: {
      title: 'Replace webhook secret',
      label: 'New webhook secret',
      help: 'Set the same value on the settings page of the app, under Webhook. GitHub events are refused while the two differ.',
      save: 'Save secret',
    },
  };

function problemOf(kind: CredentialKind, value: string): string | null {
  if (!value.trim()) return null;
  if (kind === 'webhook_secret' && !/^[\x20-\x7e]{16,256}$/.test(value.trim())) {
    return 'Use 16 to 256 letters, digits or symbols.';
  }
  return null;
}

interface ReplaceCredentialDialogProps {
  kind: CredentialKind;
  name: string;
  version: number;
  settingsUrl: string;
  onClose: () => void;
  onSaved: (integration: Integration) => void;
  /** Someone else changed it: the page reads it again. */
  onStale: () => void;
}

export function ReplaceCredentialDialog({
  kind,
  name,
  version: currentVersion,
  settingsUrl,
  onClose,
  onSaved,
  onStale,
}: ReplaceCredentialDialogProps) {
  const size = useIsDesktop() ? 'sm' : 'lg';
  const formId = useId();
  const [version] = useState(currentVersion);
  const [value, setValue] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const words = WORDS[kind];
  const problem = problemOf(kind, value);
  const ready = value.trim() !== '' && problem === null;

  async function save() {
    if (busy || !ready) return;
    setBusy(true);
    setError(null);
    const res = await replaceIntegrationCredentials(name, { version, [kind]: value });
    if (res.ok) {
      setValue('');
      return onSaved(res.data);
    }
    setBusy(false);
    // A `conflict` here is a change by someone else: this form holds the old version.
    setError(
      res.code === 'conflict'
        ? `${res.message}. Close this window and open it again.`
        : res.message,
    );
    if (res.status === 409) onStale();
  }

  function change(next: string) {
    setValue(next);
    setError(null);
  }

  return (
    <Modal open onClose={onClose} size="lg" dismissOnOutsideClick={false}>
      <ModalHeader title={words.title} description={name} />
      <ModalBody flushY>
        <Text size="supporting" color="muted">
          {words.help}
        </Text>
        <Text size="supporting">
          <Anchor href={settingsUrl} target="_blank" rel="noopener noreferrer">
            Open the settings page of the app on GitHub
          </Anchor>
        </Text>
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
          <FormField
            label={words.label}
            hint="Stored encrypted. It is never shown again."
            {...(problem && { error: problem })}
          >
            {kind === 'private_key' ? (
              <Textarea
                mono
                rows={8}
                autoComplete="off"
                spellCheck={false}
                placeholder="-----BEGIN RSA PRIVATE KEY-----"
                value={value}
                onChange={(e) => change(e.target.value)}
              />
            ) : (
              <Input
                type="password"
                mono
                autoComplete="off"
                spellCheck={false}
                value={value}
                onChange={(e) => change(e.target.value)}
              />
            )}
          </FormField>
          {error && <Alert variant="error">{error}</Alert>}
        </Form>
      </ModalBody>
      <ModalFooter>
        <Button variant="ghost" size={size} onClick={onClose} disabled={busy}>
          Cancel
        </Button>
        <Button type="submit" form={formId} size={size} disabled={busy || !ready}>
          {busy ? 'Saving…' : words.save}
        </Button>
      </ModalFooter>
    </Modal>
  );
}
