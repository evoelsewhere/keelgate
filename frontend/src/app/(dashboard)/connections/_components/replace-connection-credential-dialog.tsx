'use client';

/** @tier 3 — connections-scoped. Replaces the stored credential of a console connection. */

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
} from '@keelgate/hades';
import { useIsDesktop } from '@keelgate/components';
import { changeItem } from '@keelgate/lib/console-items-api';
import type { ConnectionItem } from '@keelgate/shared/console-items';

export function ReplaceConnectionCredentialDialog({
  connection,
  onClose,
  onSaved,
}: {
  connection: ConnectionItem;
  onClose: () => void;
  onSaved: () => void;
}) {
  const size = useIsDesktop() ? 'sm' : 'lg';
  const formId = useId();
  const [version] = useState(connection.version);
  const [credential, setCredential] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const ready = credential.trim() !== '';

  async function save() {
    if (busy || !ready) return;
    setBusy(true);
    setError(null);
    const res = await changeItem('connections', connection.name, {
      version,
      credential: credential.trim(),
    });
    if (res.ok) return onSaved();
    setBusy(false);
    setError(res.message);
  }

  return (
    <Modal open onClose={onClose} size="md" dismissOnOutsideClick={false}>
      <ModalHeader title="Replace credential" description={connection.name} />
      <ModalBody flushY>
        <Form
          id={formId}
          aria-label="Replace credential"
          gap="comfortable"
          noValidate
          onSubmit={(e) => {
            e.preventDefault();
            void save();
          }}
        >
          <FormField
            label="New credential"
            hint="The old one stays in use until you save. It is stored encrypted and never shown again."
          >
            <Input
              type="password"
              mono
              autoComplete="off"
              spellCheck={false}
              value={credential}
              onChange={(e) => {
                setCredential(e.target.value);
                setError(null);
              }}
            />
          </FormField>
          {error && <Alert variant="error">{error}</Alert>}
        </Form>
      </ModalBody>
      <ModalFooter>
        <Button variant="ghost" size={size} onClick={onClose} disabled={busy}>
          Cancel
        </Button>
        <Button type="submit" form={formId} size={size} disabled={busy || !ready}>
          {busy ? 'Saving…' : 'Save credential'}
        </Button>
      </ModalFooter>
    </Modal>
  );
}
