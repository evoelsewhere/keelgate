'use client';

/** @tier 3: factories-scoped. Gives a person a role in a factory. */

import { useState } from 'react';
import {
  Alert,
  Button,
  Modal,
  ModalBody,
  ModalColumns,
  ModalFooter,
  ModalHeader,
  RadioCard,
  RadioGroup,
  SectionLabel,
  Stack,
} from '@keelgate/hades';
import type { Factory, FactoryRole } from '@keelgate/shared/api';
import { UserPicker } from '../../../policy/_components/user-picker';
import { FACTORY_ROLES, ROLE_WORDS } from '../../_lib/factory-words';
import { setRole } from '../../_services/factories-api';

export interface AddPersonDialogProps {
  factory: Factory;
  /** The ids of those who have a role there. It changes in the list, so they are not offered. */
  known: readonly string[];
  onClose: () => void;
  onAdded: () => void;
}

export function AddPersonDialog({ factory, known, onClose, onAdded }: AddPersonDialogProps) {
  const [person, setPerson] = useState('');
  const [role, setChosenRole] = useState<FactoryRole>('viewer');
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState<string | null>(null);

  async function add() {
    if (busy || person === '') return;
    setBusy(true);
    setProblem(null);
    const res = await setRole(factory.id, person, role);
    setBusy(false);
    if (!res.ok) return setProblem(res.message);
    onAdded();
  }

  return (
    <Modal open onClose={onClose} size="wide">
      <ModalHeader
        title={`Add a person to ${factory.name}`}
        description="They reach the agents that are in the factory now and those that join it."
      />
      <ModalBody>
        <Stack gap="comfortable">
          <ModalColumns>
            <UserPicker
              value={person}
              onChange={setPerson}
              except={{
                ids: known,
                nobodyLeft: 'Everybody is in this factory already.',
                onlyThese: 'Who matches is in this factory already. Change the role in the list.',
              }}
            />
            <Stack gap="snug">
              <SectionLabel>Role</SectionLabel>
              <RadioGroup
                value={role}
                onValueChange={(v) => setChosenRole(v as FactoryRole)}
                aria-label="Role"
              >
                <Stack gap="snug">
                  {FACTORY_ROLES.map((r) => (
                    <RadioCard
                      key={r}
                      value={r}
                      selected={role === r}
                      onSelect={() => setChosenRole(r)}
                      title={ROLE_WORDS[r].title}
                      description={ROLE_WORDS[r].says}
                    />
                  ))}
                </Stack>
              </RadioGroup>
            </Stack>
          </ModalColumns>
          {problem && <Alert variant="error">{problem}</Alert>}
        </Stack>
      </ModalBody>
      <ModalFooter>
        <Button variant="ghost" size="sm" onClick={onClose}>
          Cancel
        </Button>
        <Button size="sm" disabled={busy || person === ''} onClick={() => void add()}>
          {busy ? 'Adding…' : 'Add'}
        </Button>
      </ModalFooter>
    </Modal>
  );
}
