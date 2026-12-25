'use client';

/** @tier 3 — runs-scoped. Which labels name the stage of a ticket, for those who may change the organization's agents. */

import { useState } from 'react';
import {
  Alert,
  Button,
  FormField,
  Icon,
  Input,
  Modal,
  ModalBody,
  ModalFooter,
  ModalHeader,
  Stack,
  Text,
} from '@keelgate/hades';
import { useHasScope, useTenantLocked } from '../../../_components/permissions-provider';
import { useAgentDefaults } from '../../../agents/_hooks/use-agent-defaults';

/** The longest prefix the server takes. */
const MAX = 50;

function StagesDialog({
  prefix,
  readOnly,
  onSaved,
  onClose,
}: {
  prefix: string;
  /** The organization's file decides. */
  readOnly: boolean;
  onSaved: () => void;
  onClose: () => void;
}) {
  const { error, save } = useAgentDefaults(false);
  const [draft, setDraft] = useState(prefix);
  const [saving, setSaving] = useState(false);
  const next = draft.trimStart();

  async function submit() {
    setSaving(true);
    const saved = await save({ stage_label_prefix: next });
    setSaving(false);
    if (!saved) return;
    onSaved();
    onClose();
  }

  return (
    <Modal open onClose={onClose}>
      <ModalHeader
        title="Stages"
        description="A label on GitHub names the stage of an issue or a pull request. The page only shows it."
      />
      <ModalBody>
        <Stack gap="cozy">
          {error && (
            <Alert variant="error">
              <Text size="supporting">{error.message}</Text>
            </Alert>
          )}
          {readOnly ? (
            <Stack gap="tight">
              <Text size="supporting" weight="emphasis">
                {prefix ? `Stage labels start with ${prefix}` : 'No stage is shown'}
              </Text>
              <Text size="caption" color="muted">
                This organization&apos;s settings are managed in git.
              </Text>
            </Stack>
          ) : (
            <FormField
              label="Stage labels start with"
              hint="With stage: the label stage:build shows as build. Leave it empty to show no stage."
            >
              <Input
                mono
                value={draft}
                maxLength={MAX}
                placeholder="stage:"
                autoComplete="off"
                onChange={(event) => setDraft(event.target.value)}
              />
            </FormField>
          )}
        </Stack>
      </ModalBody>
      <ModalFooter>
        <Button variant="ghost" size="sm" onClick={onClose}>
          {readOnly ? 'Close' : 'Cancel'}
        </Button>
        {!readOnly && (
          <Button size="sm" disabled={next === prefix || saving} onClick={() => void submit()}>
            {saving ? 'Saving…' : 'Save'}
          </Button>
        )}
      </ModalFooter>
    </Modal>
  );
}

/** Opens the setting. Nothing for who may not change it: the page says the stages, not how they are set. */
export function StagesButton({
  prefix,
  declared,
  onSaved,
}: {
  prefix: string;
  declared: boolean;
  onSaved: () => void;
}) {
  const canWrite = useHasScope('agents:types:write');
  const locked = useTenantLocked();
  const [open, setOpen] = useState(false);
  if (!canWrite) return null;
  return (
    <>
      <Button variant="ghost" onClick={() => setOpen(true)}>
        <Icon name="sliders-horizontal" size="xs" label="" />
        Stages
      </Button>
      {open && (
        <StagesDialog
          prefix={prefix}
          readOnly={declared || locked}
          onSaved={onSaved}
          onClose={() => setOpen(false)}
        />
      )}
    </>
  );
}
