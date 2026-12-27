'use client';

/** @tier 3: factories-scoped. Makes a factory, or changes the name and the description of one. */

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
  Textarea,
} from '@keelgate/hades';
import type { Factory } from '@keelgate/shared/api';
import { createFactory, updateFactory } from '../_services/factories-api';

/** Mirrors maxFactoryName and maxFactoryDescription in backend/internal/agents/factories.go. */
const MAX_NAME = 80;
const MAX_DESCRIPTION = 200;

export interface FactoryDialogProps {
  /** The factory to change. Without it a new one is made. */
  factory?: Factory;
  onClose: () => void;
  onSaved: (factory: Factory) => void;
}

export function FactoryDialog({ factory, onClose, onSaved }: FactoryDialogProps) {
  const id = useId();
  const [name, setName] = useState(factory?.name ?? '');
  const [description, setDescription] = useState(factory?.description ?? '');
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState<string | null>(null);
  const body = { name: name.trim(), description: description.trim() };
  const same =
    factory !== undefined &&
    body.name === factory.name &&
    body.description === (factory.description ?? '');

  async function save() {
    if (busy || body.name === '' || same) return;
    setBusy(true);
    setProblem(null);
    const res = await (factory ? updateFactory(factory.id, body) : createFactory(body));
    setBusy(false);
    if (!res.ok) return setProblem(res.message);
    onSaved(res.data);
  }

  return (
    <Modal open onClose={onClose} dismissOnOutsideClick={false}>
      <ModalHeader
        title={factory ? 'Edit factory' : 'New factory'}
        description="A team of agents, with the triggers that start them."
      />
      <ModalBody>
        <Form id={id} onSubmit={() => void save()}>
          <Stack gap="comfortable">
            <FormField label="Name" id={`${id}-name`} required>
              <Input
                id={`${id}-name`}
                value={name}
                maxLength={MAX_NAME}
                placeholder="Support"
                autoFocus
                onChange={(e) => setName(e.target.value)}
              />
            </FormField>
            <FormField label="Description" id={`${id}-description`} hint="What it is for.">
              <Textarea
                id={`${id}-description`}
                value={description}
                rows={2}
                maxLength={MAX_DESCRIPTION}
                placeholder="Answers questions of customers."
                onChange={(e) => setDescription(e.target.value)}
              />
            </FormField>
            {problem && <Alert variant="error">{problem}</Alert>}
          </Stack>
        </Form>
      </ModalBody>
      <ModalFooter>
        <Button variant="ghost" size="sm" onClick={onClose}>
          Cancel
        </Button>
        <Button type="submit" form={id} size="sm" disabled={busy || body.name === '' || same}>
          {factory ? (busy ? 'Saving…' : 'Save') : busy ? 'Creating…' : 'Create factory'}
        </Button>
      </ModalFooter>
    </Modal>
  );
}
