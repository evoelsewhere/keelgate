'use client';

/** @tier 3 — mcp-gateway-scoped. Replaces the stored values of a server's credential headers. */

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
import type { McpServerItem } from '@keelgate/shared/console-items';
import { ServerTest, useServerTest } from './server-test';

export function ReplaceServerCredentialDialog({
  server,
  onClose,
  onSaved,
}: {
  server: McpServerItem;
  onClose: () => void;
  onSaved: () => void;
}) {
  const size = useIsDesktop() ? 'sm' : 'lg';
  const formId = useId();
  const [version] = useState(server.version);
  const headers = server.auth_headers ?? [];
  const [values, setValues] = useState<string[]>(() => headers.map(() => ''));
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const test = useServerTest();

  const auth = headers.map((h, i) => ({ ...h, value: values[i]?.trim() ?? '' }));
  const ready = auth.some((h) => h.value);
  // A test sends typed values only, so it needs all of them.
  const testable = auth.every((h) => h.value);

  async function save() {
    if (busy || !ready) return;
    setBusy(true);
    setError(null);
    const res = await changeItem('mcp-servers', server.name, { version, auth_headers: auth });
    if (res.ok) return onSaved();
    setBusy(false);
    setError(res.message);
  }

  return (
    <Modal open onClose={onClose} size="lg" dismissOnOutsideClick={false}>
      <ModalHeader title="Replace credential" description={server.name} />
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
          {headers.map((header, i) => (
            <FormField
              key={header.name}
              label={header.name}
              hint={
                headers.length > 1
                  ? 'Leave empty to keep the stored value.'
                  : 'The old value stays in use until you save.'
              }
            >
              <Input
                type="password"
                mono
                autoComplete="off"
                spellCheck={false}
                value={values[i]}
                onChange={(e) => {
                  setValues(values.map((v, j) => (j === i ? e.target.value : v)));
                  setError(null);
                  test.reset();
                }}
              />
            </FormField>
          ))}
          <ServerTest
            test={test}
            disabled={!testable}
            label="Test new credential"
            onTest={() =>
              void test.run({
                endpoint: server.endpoint,
                auth_headers: auth,
                headers: server.headers ?? [],
              })
            }
          />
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
