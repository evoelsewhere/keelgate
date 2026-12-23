'use client';

/**
 * @tier 3 — connections-scoped. Adds a console connection, or changes one. The
 * credential is write only: it lives in this form, and closing the dialog drops it.
 */

import { useId, useState } from 'react';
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
  SegmentedControl,
  Stack,
  Textarea,
} from '@keelgate/hades';
import { HeaderRows, MoreSettings, useIsDesktop } from '@keelgate/components';
import { changeItem, createItem } from '@keelgate/lib/console-items-api';
import type { ConnectionItem } from '@keelgate/shared/console-items';
import {
  changeBody,
  connectionProblems,
  createBody,
  formOfConnection,
  newConnectionForm,
  normalHost,
  type ConnectionForm,
  type ConnectionKind,
} from './connection-form';

const CREDENTIAL_LABEL: Record<ConnectionKind, string> = {
  apikey: 'API key or token',
  kubernetes: 'Service account token',
};

interface ConnectionFormDialogProps {
  /** The connection to change. Without one the dialog adds. */
  connection?: ConnectionItem;
  onClose: () => void;
  onSaved: (name: string) => void;
}

export function ConnectionFormDialog({ connection, onClose, onSaved }: ConnectionFormDialogProps) {
  const size = useIsDesktop() ? 'sm' : 'lg';
  const formId = useId();
  // The version the form was filled from: a later change by someone else is refused.
  const [version] = useState(connection?.version ?? 0);
  const [form, setForm] = useState<ConnectionForm>(() =>
    connection ? formOfConnection(connection) : newConnectionForm(),
  );
  const [refusedForCredential, setRefusedForCredential] = useState(false);
  const [submitted, setSubmitted] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const editing = connection !== undefined;
  const moved = editing && normalHost(form.host) !== connection.base_host;
  const needsCredential = !editing || moved || refusedForCredential;
  const problems = connectionProblems(form, needsCredential);
  if (editing) problems.name = null;
  const shown = (problem: string | null) => (submitted && problem ? { error: problem } : {});
  const apikey = form.kind === 'apikey';

  function set(patch: Partial<ConnectionForm>) {
    setForm((before) => ({ ...before, ...patch }));
    setError(null);
  }

  async function save() {
    setSubmitted(true);
    if (busy || Object.values(problems).some(Boolean)) return;
    setBusy(true);
    setError(null);
    const res = editing
      ? await changeItem('connections', connection.name, changeBody(form, version))
      : await createItem('connections', createBody(form));
    if (res.ok) return onSaved(form.name);
    setBusy(false);
    if (res.code === 'credential_required') setRefusedForCredential(true);
    setError(res.message);
  }

  const caField = (
    <FormField
      label="Certificate authority (optional)"
      hint="PEM certificates, when the host's certificate is not from a public authority."
    >
      <Textarea
        mono
        rows={4}
        spellCheck={false}
        placeholder="-----BEGIN CERTIFICATE-----"
        value={form.caCert}
        onChange={(e) => set({ caCert: e.target.value })}
      />
    </FormField>
  );

  return (
    <Modal open onClose={onClose} size="lg" dismissOnOutsideClick={false}>
      <ModalHeader
        title={editing ? 'Edit connection' : 'Add connection'}
        description={
          editing ? connection.name : 'Agents reach the host without seeing the credential.'
        }
      />
      <ModalBody flushY>
        <Form
          id={formId}
          aria-label={editing ? 'Edit connection' : 'Add connection'}
          gap="comfortable"
          noValidate
          onSubmit={(e) => {
            e.preventDefault();
            void save();
          }}
        >
          {!editing && (
            <>
              <Stack direction="horizontal">
                <SegmentedControl
                  aria-label="Kind of connection"
                  value={form.kind}
                  onChange={(kind) => set({ kind: kind as ConnectionKind })}
                  options={[
                    { value: 'apikey', label: 'API key' },
                    { value: 'kubernetes', label: 'Kubernetes' },
                  ]}
                />
              </Stack>
              <FormField
                label="Name"
                hint="Used in scopes and by agents. It cannot be changed later."
                {...shown(problems.name)}
              >
                <Input mono value={form.name} onChange={(e) => set({ name: e.target.value })} />
              </FormField>
            </>
          )}
          <FormField
            label="Host"
            hint={
              editing
                ? 'A new host needs the credential again. A stored credential is only sent to the host it was saved with.'
                : 'Add the port when it is not 443.'
            }
            {...shown(problems.host)}
          >
            <Input
              mono
              spellCheck={false}
              placeholder={apikey ? 'api.example.com' : 'k8s.example.com:6443'}
              value={form.host}
              onChange={(e) => set({ host: e.target.value })}
            />
          </FormField>
          {needsCredential && (
            <FormField
              label={CREDENTIAL_LABEL[form.kind]}
              hint="Stored encrypted. It is never shown again."
              {...shown(problems.credential)}
            >
              <Input
                type="password"
                mono
                autoComplete="off"
                spellCheck={false}
                value={form.credential}
                onChange={(e) => set({ credential: e.target.value })}
              />
            </FormField>
          )}
          {apikey ? (
            <>
              <HeaderRows
                label="Header"
                hint={'Without one, the credential is sent as "Authorization: Bearer".'}
                withPrefix
                rows={form.headers}
                onChange={(headers) => set({ headers })}
              />
              <MoreSettings open={Boolean(form.placeholderEnv || form.gitUser || form.caCert)}>
                <FormField
                  label="Sandbox variable (optional)"
                  hint="An environment variable set to a placeholder, for a client that will not send a request without one."
                >
                  <Input
                    mono
                    spellCheck={false}
                    placeholder="EXAMPLE_API_KEY"
                    value={form.placeholderEnv}
                    onChange={(e) => set({ placeholderEnv: e.target.value })}
                  />
                </FormField>
                <FormField
                  label="Git user (optional)"
                  hint="Sends the credential as the password of this user on git over HTTPS."
                >
                  <Input
                    mono
                    spellCheck={false}
                    value={form.gitUser}
                    onChange={(e) => set({ gitUser: e.target.value })}
                  />
                </FormField>
                {caField}
              </MoreSettings>
            </>
          ) : (
            caField
          )}
          {error && <Alert variant="error">{error}</Alert>}
        </Form>
      </ModalBody>
      <ModalFooter>
        <Button variant="ghost" size={size} onClick={onClose} disabled={busy}>
          Cancel
        </Button>
        <Button type="submit" form={formId} size={size} disabled={busy}>
          {busy ? 'Saving…' : editing ? 'Save changes' : 'Add connection'}
        </Button>
      </ModalFooter>
    </Modal>
  );
}
