'use client';

/**
 * @tier 3: factories-scoped. Sends a change of an agent or a trigger as a pull request: its title first, then what to know when
 * the file moved on in the branch, then the address of the pull request.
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
  Stack,
  Text,
} from '@keelgate/hades';
import type { FactoryProposal } from '@keelgate/shared/api';
import type { ProposalFactory } from '../_hooks/use-proposal-factory';
import { proposeChange } from '../_services/factories-api';

const MAX_TITLE = 120;

export interface ProposeDialogProps {
  into: ProposalFactory;
  kind: FactoryProposal['kind'];
  itemId: string;
  /** What the person calls the item. */
  name: string;
  /** What a PATCH of the item takes. */
  change: object;
  /** Closes without a pull request, so the form keeps what was typed. */
  onCancel: () => void;
  /** Closes after the pull request was opened. */
  onDone: () => void;
}

export function ProposeDialog({
  into,
  kind,
  itemId,
  name,
  change,
  onCancel,
  onDone,
}: ProposeDialogProps) {
  const formId = useId();
  const [title, setTitle] = useState(`Change ${name}`.slice(0, MAX_TITLE));
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState<string | null>(null);
  /** What the branch says about a file that moved on, and where to look at it. */
  const [moved, setMoved] = useState<{ message: string; url: string } | null>(null);
  const [opened, setOpened] = useState<FactoryProposal | null>(null);
  const { repository } = into.factory.import!;

  async function send() {
    if (busy || !title.trim()) return;
    setBusy(true);
    setProblem(null);
    const res = await proposeChange(into.factory.id, {
      kind,
      item_id: itemId,
      change,
      title: title.trim(),
      ...(moved && { on_top: true }),
    });
    setBusy(false);
    if (res.ok) {
      setOpened(res.data);
      into.refresh();
      return;
    }
    if (res.status === 409 && res.details['reason'] === 'file_moved') {
      setMoved({ message: res.message, url: String(res.details['url'] ?? '') });
    } else setProblem(res.message);
  }

  if (opened) {
    return (
      <Modal open onClose={onDone} size="sm">
        <ModalHeader title="Pull request opened" />
        <ModalBody>
          <Text size="supporting" role="status" style={{ overflowWrap: 'anywhere' }}>
            <Anchor href={opened.url} target="_blank" rel="noopener noreferrer">
              {repository}#{opened.number}
            </Anchor>{' '}
            holds your change. It applies here once it is merged and synced.
          </Text>
        </ModalBody>
        <ModalFooter>
          <Button size="sm" onClick={onDone}>
            Done
          </Button>
        </ModalFooter>
      </Modal>
    );
  }

  return (
    <Modal open onClose={busy ? () => {} : onCancel} size="sm" dismissOnOutsideClick={false}>
      <ModalHeader
        title="Propose change"
        description={`Opens a pull request in ${repository}. Nothing changes here until it is merged and synced.`}
      />
      <ModalBody>
        <Form
          id={formId}
          aria-label="Propose change"
          gap="cozy"
          noValidate
          onSubmit={(e) => {
            e.preventDefault();
            void send();
          }}
        >
          <FormField label="Title of the pull request" id={`${formId}-title`}>
            <Input
              id={`${formId}-title`}
              value={title}
              maxLength={MAX_TITLE}
              disabled={busy}
              onChange={(e) => setTitle(e.target.value)}
            />
          </FormField>
          {moved && (
            <Alert variant="warning">
              <Stack gap="snug">
                <Text size="supporting" style={{ overflowWrap: 'anywhere' }}>
                  {moved.message}.
                </Text>
                <Text size="caption" color="muted">
                  <Anchor href={moved.url} target="_blank" rel="noopener noreferrer">
                    See what changed
                  </Anchor>
                  . Your change is made on top of it, and what changed there stays.
                </Text>
              </Stack>
            </Alert>
          )}
          {problem && <Alert variant="error">{problem}</Alert>}
        </Form>
      </ModalBody>
      <ModalFooter>
        <Button variant="ghost" size="sm" disabled={busy} onClick={onCancel}>
          Cancel
        </Button>
        <Button type="submit" form={formId} size="sm" disabled={busy || !title.trim()}>
          {busy ? 'Opening…' : moved ? 'Open it all the same' : 'Open pull request'}
        </Button>
      </ModalFooter>
    </Modal>
  );
}
