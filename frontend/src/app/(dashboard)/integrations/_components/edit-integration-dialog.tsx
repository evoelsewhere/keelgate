'use client';

/** @tier 3 — integrations-scoped. The settings of an integration created in the console. */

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
  Stack,
  ToggleRow,
} from '@keelgate/hades';
import { ACCOUNT_KIND, PROVIDER_LABEL, useIsDesktop } from '@keelgate/components';
import type { Integration, IntegrationConsole, IntegrationProvider } from '@keelgate/shared/api';
import { isFormProvider, PROVIDER_GUIDES } from '../_providers';
import { updateIntegration } from '../_services/integrations-api';

interface EditIntegrationDialogProps {
  name: string;
  provider: IntegrationProvider;
  displayName: string;
  settings: IntegrationConsole;
  onClose: () => void;
  onSaved: (integration: Integration) => void;
  /** Someone else changed it: the page reads it again. */
  onStale: () => void;
}

export function EditIntegrationDialog({
  name,
  provider,
  displayName,
  settings,
  onClose,
  onSaved,
  onStale,
}: EditIntegrationDialogProps) {
  const size = useIsDesktop() ? 'sm' : 'lg';
  const formId = useId();
  // The version the form was filled from: a later change by someone else is refused.
  const [version] = useState(settings.version);
  const [label, setLabel] = useState(displayName);
  const [tools, setTools] = useState(settings.tools);
  const [feedback, setFeedback] = useState(settings.feedback);
  const [linking, setLinking] = useState(settings.account_linking);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const providerName = PROVIDER_LABEL[provider];
  const guide = isFormProvider(provider) ? PROVIDER_GUIDES[provider] : undefined;
  // A form's client id is optional: without one there is nothing to link with.
  const noClient = guide !== undefined && !settings.client_id && !settings.account_linking;

  async function save() {
    if (busy) return;
    setBusy(true);
    setError(null);
    const res = await updateIntegration(name, {
      version,
      display_name: label.trim(),
      tools,
      feedback,
      account_linking: linking,
    });
    if (res.ok) return onSaved(res.data);
    setBusy(false);
    // A `conflict` here is a change by someone else: this form holds the old version.
    setError(
      res.code === 'conflict'
        ? `${res.message}. Close this window and open it again.`
        : res.message,
    );
    if (res.status === 409) onStale();
  }

  return (
    <Modal open onClose={onClose} size="lg" dismissOnOutsideClick={false}>
      <ModalHeader title="Edit integration" description={name} />
      <ModalBody flushY>
        <Form
          id={formId}
          aria-label="Edit integration"
          gap="comfortable"
          noValidate
          onSubmit={(e) => {
            e.preventDefault();
            void save();
          }}
        >
          <FormField
            label="Display name"
            hint={`Leave empty to use the name of the ${guide ? ACCOUNT_KIND[provider] : 'GitHub account'}.`}
          >
            <Input maxLength={128} value={label} onChange={(e) => setLabel(e.target.value)} />
          </FormField>
          <Stack gap="none">
            <ToggleRow
              label={`${providerName} tools for agents`}
              description={
                guide?.toolsNote ?? `Agents that are allowed to can use ${providerName} tools.`
              }
              checked={tools}
              onChange={setTools}
            />
            {(guide?.feedback ?? true) && (
              <ToggleRow
                label={`Write results back to ${providerName}`}
                description={
                  guide
                    ? 'A run shows how it went on the message that started it.'
                    : 'A run shows how it went on the issue, pull request or commit that started it.'
                }
                checked={feedback}
                onChange={setFeedback}
              />
            )}
            {!guide?.clientSignsIn && (
              <ToggleRow
                label="Account linking"
                description={
                  noClient
                    ? 'Add a client id and secret first, under Replace credential. That turns it on.'
                    : `People can link their ${providerName} account, so that runs they start count as theirs.`
                }
                checked={linking}
                onChange={setLinking}
                disabled={noClient}
              />
            )}
          </Stack>
          {error && <Alert variant="error">{error}</Alert>}
        </Form>
      </ModalBody>
      <ModalFooter>
        <Button variant="ghost" size={size} onClick={onClose} disabled={busy}>
          Cancel
        </Button>
        <Button type="submit" form={formId} size={size} disabled={busy}>
          {busy ? 'Saving…' : 'Save changes'}
        </Button>
      </ModalFooter>
    </Modal>
  );
}
