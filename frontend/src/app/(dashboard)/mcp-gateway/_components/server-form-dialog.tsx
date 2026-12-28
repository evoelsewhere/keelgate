'use client';

/**
 * @tier 3 — mcp-gateway-scoped. Adds a console MCP server, or changes one. A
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
  ModalColumns,
  ModalFooter,
  ModalHeader,
} from '@keelgate/hades';
import { HeaderRows, MoreSettings, useIsDesktop } from '@keelgate/components';
import { changeItem, createItem } from '@keelgate/lib/console-items-api';
import type { McpServerItem } from '@keelgate/shared/console-items';
import {
  changeBody,
  createBody,
  formOfServer,
  keepsStored,
  newServerForm,
  serverName,
  serverProblems,
  testPlan,
  unfilled,
  type ServerForm,
} from './server-form';
import { ServerTest, useServerTest } from './server-test';

/** A form somebody else filled in, such as a plugin's server. */
export interface ServerPrefill {
  form: ServerForm;
  /** Says where the values come from. */
  note: React.ReactNode;
  /** What each credential header's value is, by header name. */
  secrets: Record<string, string>;
}

interface ServerFormDialogProps {
  /** The server to change. Without one the dialog adds. */
  server?: McpServerItem;
  prefill?: ServerPrefill;
  onClose: () => void;
  onSaved: (name: string) => void;
}

export function ServerFormDialog({ server, prefill, onClose, onSaved }: ServerFormDialogProps) {
  const size = useIsDesktop() ? 'sm' : 'lg';
  const formId = useId();
  // The version the form was filled from: a later change by someone else is refused.
  const [version] = useState(server?.version ?? 0);
  const [form, setForm] = useState<ServerForm>(
    () => prefill?.form ?? (server ? formOfServer(server) : newServerForm()),
  );
  const [submitted, setSubmitted] = useState(false);
  const [testAsked, setTestAsked] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const test = useServerTest();

  const editing = server !== undefined;
  const title = editing ? 'Edit MCP server' : 'Add MCP server';
  const problems = serverProblems(form, server);
  const plan = testPlan(form, server);
  const stale = editing && form.auth.some((row) => !keepsStored(row, form, server));
  const shown = (problem: string | null, asked = submitted) =>
    asked && problem ? { error: problem } : {};

  function set(patch: Partial<ServerForm>) {
    setForm((before) => ({ ...before, ...patch }));
    setError(null);
    test.reset();
  }

  function handleTest() {
    setTestAsked(true);
    if (!plan.saved && (problems.endpoint || problems.auth || problems.headers)) return;
    // A test of typed values needs every one of them: there is nothing stored to fall back on.
    if (!plan.saved && form.auth.some((row) => row.name.trim() && !row.value)) return;
    void test.run(plan.body);
  }

  async function save() {
    setSubmitted(true);
    if (busy || Object.values(problems).some(Boolean)) return;
    setBusy(true);
    setError(null);
    const res = editing
      ? await changeItem('mcp-servers', server.name, changeBody(form, version))
      : await createItem('mcp-servers', createBody(form));
    if (res.ok) return onSaved(serverName(form));
    setBusy(false);
    setError(res.message);
  }

  const asked = submitted || testAsked;

  const address = (
    <FormField
      label="Address"
      {...(editing && {
        hint: 'A new host, port or scheme needs the credential again. A stored credential is only sent where it was saved for.',
      })}
      {...shown(problems.endpoint, asked || !!unfilled(form.endpoint))}
    >
      <Input
        type="url"
        mono
        spellCheck={false}
        placeholder="https://mcp.example.com/mcp"
        value={form.endpoint}
        onChange={(e) => set({ endpoint: e.target.value })}
      />
    </FormField>
  );

  return (
    <Modal open onClose={onClose} size="wide" dismissOnOutsideClick={false}>
      <ModalHeader
        title={title}
        description={
          editing ? server.name : 'Agents call its tools through the platform, which holds the key.'
        }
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
          {prefill && <Alert variant="info">{prefill.note}</Alert>}
          <ModalColumns>
            <FormField label="Display name">
              <Input
                value={form.displayName}
                onChange={(e) => set({ displayName: e.target.value })}
              />
            </FormField>
            {editing ? (
              address
            ) : (
              <FormField
                label="Name"
                hint="Used in the scopes of its tools. It cannot be changed later."
                {...shown(problems.name)}
              >
                <Input
                  mono
                  value={serverName(form)}
                  onChange={(e) => set({ name: e.target.value })}
                />
              </FormField>
            )}
          </ModalColumns>
          {!editing && address}
          <HeaderRows
            label="Credential header"
            hint={
              stale
                ? 'Enter the values again for the new address or header name.'
                : 'Stored encrypted and never shown again.'
            }
            withPrefix
            withValue
            secretValue
            valuePlaceholder={(row) => (keepsStored(row, form, server) ? 'Unchanged' : undefined)}
            valueLabel={(row) => prefill?.secrets[row.name]}
            rows={form.auth}
            onChange={(auth) => set({ auth })}
          />
          {asked && problems.auth && <Alert variant="error">{problems.auth}</Alert>}
          <MoreSettings open={form.headers.length > 0}>
            <HeaderRows
              label="Plain header"
              hint="Sent with every request. Not for a credential: these values are shown."
              withValue
              rows={form.headers}
              onChange={(headers) => set({ headers })}
            />
            {asked && problems.headers && <Alert variant="error">{problems.headers}</Alert>}
            <FormField
              label="Read tools again every (minutes)"
              hint="15 minutes when empty."
              {...shown(problems.minutes)}
            >
              <Input
                inputMode="numeric"
                value={form.minutes}
                onChange={(e) => set({ minutes: e.target.value })}
              />
            </FormField>
          </MoreSettings>
          <ServerTest
            test={test}
            onTest={handleTest}
            label={plan.saved && plan.leftOut ? 'Test saved server' : 'Test connection'}
            {...(plan.leftOut && {
              note: 'Your changes are not part of this test. To test them, enter the credential values again.',
            })}
          />
          {error && <Alert variant="error">{error}</Alert>}
        </Form>
      </ModalBody>
      <ModalFooter>
        <Button variant="ghost" size={size} onClick={onClose} disabled={busy}>
          Cancel
        </Button>
        <Button type="submit" form={formId} size={size} disabled={busy}>
          {busy ? 'Saving…' : editing ? 'Save changes' : 'Add server'}
        </Button>
      </ModalFooter>
    </Modal>
  );
}
