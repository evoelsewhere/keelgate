'use client';

/** @tier 3 — policy-scoped. Adds an application that signs people in, or changes one. */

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
  Textarea,
} from '@keelgate/hades';
import { useIsDesktop } from '@keelgate/components';
import { changeItem, createItem } from '@keelgate/lib/console-items-api';
import type { OAuthClientItem } from '@keelgate/shared/console-items';
import {
  applicationProblems,
  changeBody,
  createBody,
  formOfApplication,
  newApplicationForm,
  type ApplicationForm,
} from '../_utils/application-form';

export function ApplicationFormDialog({
  application,
  onClose,
  onSaved,
}: {
  /** The application to change. Without one the dialog adds. */
  application?: OAuthClientItem;
  onClose: () => void;
  onSaved: () => void;
}) {
  const size = useIsDesktop() ? 'sm' : 'lg';
  const formId = useId();
  // The version the form was filled from: a later change by someone else is refused.
  const [version] = useState(application?.version ?? 0);
  const [form, setForm] = useState<ApplicationForm>(() =>
    application ? formOfApplication(application) : newApplicationForm(),
  );
  const [submitted, setSubmitted] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const editing = application !== undefined;
  const title = editing ? 'Edit application' : 'Add application';
  const problems = applicationProblems(form);
  if (editing) problems.clientId = null;
  const shown = (problem: string | null) => (submitted && problem ? { error: problem } : {});

  function set(patch: Partial<ApplicationForm>) {
    setForm((before) => ({ ...before, ...patch }));
    setError(null);
  }

  async function save() {
    setSubmitted(true);
    if (busy || Object.values(problems).some(Boolean)) return;
    setBusy(true);
    setError(null);
    const res = editing
      ? await changeItem('oauth-clients', application.name, changeBody(form, version))
      : await createItem('oauth-clients', createBody(form));
    if (res.ok) return onSaved();
    setBusy(false);
    setError(res.message);
  }

  return (
    <Modal open onClose={onClose} size="lg" dismissOnOutsideClick={false}>
      <ModalHeader
        title={title}
        description={editing ? application.client_id : 'It signs people in. It has no secret.'}
      />
      <ModalBody flushY>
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
          {!editing && (
            <FormField
              label="Client id"
              hint="What the application sends to identify itself. It cannot be changed later."
              {...shown(problems.clientId)}
            >
              <Input
                mono
                spellCheck={false}
                value={form.clientId}
                onChange={(e) => set({ clientId: e.target.value })}
              />
            </FormField>
          )}
          <FormField
            label="Name"
            hint="Shown on the page where a person allows it."
            {...shown(problems.clientName)}
          >
            <Input value={form.clientName} onChange={(e) => set({ clientName: e.target.value })} />
          </FormField>
          <FormField
            label="Redirect addresses, one per line"
            hint="https, or http on this computer. Each must match exactly."
            {...shown(problems.uris)}
          >
            <Textarea
              mono
              rows={3}
              spellCheck={false}
              placeholder="https://app.example.com/oauth/callback"
              value={form.uris}
              onChange={(e) => set({ uris: e.target.value })}
            />
          </FormField>
          {error && <Alert variant="error">{error}</Alert>}
        </Form>
      </ModalBody>
      <ModalFooter>
        <Button variant="ghost" size={size} onClick={onClose} disabled={busy}>
          Cancel
        </Button>
        <Button type="submit" form={formId} size={size} disabled={busy}>
          {busy ? 'Saving…' : editing ? 'Save changes' : 'Add application'}
        </Button>
      </ModalFooter>
    </Modal>
  );
}
