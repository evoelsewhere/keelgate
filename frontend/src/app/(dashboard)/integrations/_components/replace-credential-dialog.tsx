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
import { PROVIDER_LABEL, useIsDesktop } from '@keelgate/components';
import type { Integration, IntegrationProvider } from '@keelgate/shared/api';
import { isFormProvider, PROVIDER_GUIDES, refusalWords } from '../_providers';
import { replaceIntegrationCredentials, type Refusal } from '../_services/integrations-api';

/** `private_key` and `comment_token` are GitHub's. `token` and `client` are of the providers with a form. */
export type CredentialKind =
  'private_key' | 'webhook_secret' | 'comment_token' | 'token' | 'client';

interface Words {
  title: string;
  label: string;
  help: string;
  save: string;
  link: string;
  problem: (value: string) => string | null;
}

const NEW_TOKEN_URL = 'https://github.com/settings/personal-access-tokens/new';

const githubSecretProblem = (value: string) =>
  /^[\x20-\x7e]{16,256}$/.test(value) ? null : 'Use 16 to 256 letters, digits or symbols.';

function wordsFor(provider: IntegrationProvider, kind: CredentialKind): Words {
  if (!isFormProvider(provider)) {
    if (kind === 'comment_token') {
      return {
        title: 'Set comment account',
        label: 'Token of the account',
        help: 'Agents post new issue and pull request comments, and the pictures in them, as the account this token belongs to. Sign in to GitHub as that account and make a fine-grained token for the same repositories, with write access to Issues and Pull requests. It is checked before it is saved. When it expires, comments fail until you save a new one.',
        save: 'Save token',
        link: 'Make a fine-grained token on GitHub',
        problem: (value) =>
          /^[\x21-\x7e]+$/.test(value) ? null : 'Paste the value with no spaces.',
      };
    }
    return kind === 'private_key'
      ? {
          title: 'Replace private key',
          label: 'New private key',
          help: 'Make a new key on the settings page of the app, under Private keys. GitHub downloads a file: paste all of its text here. Delete the old key there once this one is saved.',
          save: 'Save key',
          link: 'Open the settings page of the app on GitHub',
          problem: () => null,
        }
      : {
          title: 'Replace webhook secret',
          label: 'New webhook secret',
          help: 'Set the same value on the settings page of the app, under Webhook. GitHub events are refused while the two differ.',
          save: 'Save secret',
          link: 'Open the settings page of the app on GitHub',
          problem: githubSecretProblem,
        };
  }
  const guide = PROVIDER_GUIDES[provider];
  const name = PROVIDER_LABEL[provider];
  const link = guide.settingsLabel;
  if (kind === 'token') {
    return {
      title: guide.token.replace,
      label: `New ${guide.token.label}`,
      help: `Create it in ${name}. It is tested before it is saved. Remove the old one there afterwards.`,
      save: 'Save',
      link,
      problem: (value) => (/^[\x21-\x7e]+$/.test(value) ? null : 'Paste the value with no spaces.'),
    };
  }
  if (kind === 'client') {
    return {
      title: 'Replace client id and secret',
      label: `New ${guide.client.secret}`,
      help: `The sign-in client of account linking, from ${name}. Saving it turns account linking on.`,
      save: 'Save client',
      link,
      problem: () => null,
    };
  }
  const secret = guide.secret;
  return {
    title: secret?.replace ?? '',
    label: `New ${secret?.label ?? ''}`,
    help: `Set the same value in ${name}. Events are refused while the two differ.`,
    save: 'Save',
    link,
    problem: secret?.problem ?? (() => null),
  };
}

interface ReplaceCredentialDialogProps {
  kind: CredentialKind;
  name: string;
  provider: IntegrationProvider;
  version: number;
  settingsUrl: string;
  /** The stored client id, which is not a secret. */
  clientId?: string | undefined;
  onClose: () => void;
  onSaved: (integration: Integration) => void;
  /** Someone else changed it: the page reads it again. */
  onStale: () => void;
}

export function ReplaceCredentialDialog({
  kind,
  name,
  provider,
  version: currentVersion,
  settingsUrl,
  clientId: storedClientId,
  onClose,
  onSaved,
  onStale,
}: ReplaceCredentialDialogProps) {
  const size = useIsDesktop() ? 'sm' : 'lg';
  const formId = useId();
  const [version] = useState(currentVersion);
  const [value, setValue] = useState('');
  const [clientId, setClientId] = useState(storedClientId ?? '');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [refusal, setRefusal] = useState<Refusal | null>(null);
  const words = wordsFor(provider, kind);
  const linkUrl = kind === 'comment_token' ? NEW_TOKEN_URL : settingsUrl;
  const field = kind === 'client' ? 'client_secret' : kind;
  const guide = isFormProvider(provider) ? PROVIDER_GUIDES[provider] : undefined;
  // The token of such a provider is the secret of a client, which may be another one now.
  const withClient = kind === 'client' || (kind === 'token' && guide?.clientSignsIn === true);
  const refused = (at: string) =>
    refusal?.field === at && isFormProvider(provider)
      ? refusalWords(PROVIDER_GUIDES[provider], refusal)
      : null;
  const problem = value.trim() ? words.problem(value.trim()) : null;
  const shown = problem ?? refused(field);
  const ready = value.trim() !== '' && problem === null && (!withClient || clientId.trim() !== '');

  async function save() {
    if (busy || !ready) return;
    setBusy(true);
    setError(null);
    setRefusal(null);
    const res = await replaceIntegrationCredentials(
      name,
      kind === 'client'
        ? { version, client_id: clientId.trim(), client_secret: value.trim() }
        : { version, [kind]: value, ...(withClient && { client_id: clientId.trim() }) },
    );
    if (res.ok) {
      setValue('');
      return onSaved(res.data);
    }
    setBusy(false);
    if (res.refusal && isFormProvider(provider)) {
      // A refusal of another field than the ones here is said below them.
      if (res.refusal.field === field || (withClient && res.refusal.field === 'client_id')) {
        return setRefusal(res.refusal);
      }
      return setError(refusalWords(PROVIDER_GUIDES[provider], res.refusal));
    }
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
    setRefusal(null);
  }

  const clientIdError = refused('client_id');

  return (
    <Modal open onClose={onClose} size="lg" dismissOnOutsideClick={false}>
      <ModalHeader title={words.title} description={name} />
      <ModalBody flushY>
        <Text size="supporting" color="muted">
          {words.help}
        </Text>
        <Text size="supporting">
          <Anchor href={linkUrl} target="_blank" rel="noopener noreferrer">
            {words.link}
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
          {withClient && guide && (
            <FormField label={guide.client.id} {...(clientIdError && { error: clientIdError })}>
              <Input
                mono
                autoComplete="off"
                spellCheck={false}
                value={clientId}
                onChange={(e) => {
                  setClientId(e.target.value);
                  setRefusal(null);
                }}
              />
            </FormField>
          )}
          <FormField
            label={words.label}
            hint="Stored encrypted. It is never shown again."
            {...(shown && { error: shown })}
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
